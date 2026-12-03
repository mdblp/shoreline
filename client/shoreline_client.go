package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"sync"
	"time"

	"github.com/mdblp/go-common/v2/blperr"
	"github.com/mdblp/go-common/v2/clients/status"
	"github.com/mdblp/go-common/v2/http/request"
	log "github.com/sirupsen/logrus"
)

const (
	serverAuthErrorKind = "shoreline-connection"

	defaultTokenRefreshInterval = 6 * time.Hour
	defaultTokenGetInterval     = 30 * time.Second
	// serverLoginTimeout bounds a single /serverlogin call, whatever the configuration of the http client
	serverLoginTimeout = 30 * time.Second
)

type (
	Client struct {
		host        string       // host url
		httpClient  *http.Client // store a reference to the http client so we can reuse it
		config      *Config      // Configuration for the client
		mut         sync.Mutex
		serverToken string // stores the most recently received server token, guarded by mut
		closed      bool   // set by Close, guarded by mut

		ctx    context.Context    // cancelled by Close: stops the token loop and aborts in-flight requests
		cancel context.CancelFunc // cancels ctx
		wg     sync.WaitGroup     // tracks Start, from its initial login to the end of the token loop
	}

	Builder struct {
		host       string       // host url
		httpClient *http.Client // store a reference to the http client so we can reuse it
		config     *Config      // Configuration for the client

	}

	Config struct {
		Name                 string        `json:"name"`                 // The name of this server for use in obtaining a server token
		Secret               string        `json:"secret"`               // The secret used along with the name to obtain a server token
		TokenRefreshInterval time.Duration `json:"tokenRefreshInterval"` // The amount of time between refreshes of the server token
		TokenGetInterval     time.Duration `json:"tokenGetInterval"`     // The amount of time between attempts to get the server token
	}
)

func NewShorelineClientBuilder() *Builder {
	return &Builder{
		config: &Config{
			TokenRefreshInterval: defaultTokenRefreshInterval,
			TokenGetInterval:     defaultTokenGetInterval,
		},
	}
}

// WithHost set the host
func (b *Builder) WithHost(host string) *Builder {
	b.host = host
	return b
}

// WithHTTPClient set the HTTP client
func (b *Builder) WithHTTPClient(httpClient *http.Client) *Builder {
	b.httpClient = httpClient
	return b
}

// WithName sets the name of the server (config)
func (b *Builder) WithName(val string) *Builder {
	b.config.Name = val
	return b
}

// WithSecret sets the secret (config)
func (b *Builder) WithSecret(val string) *Builder {
	b.config.Secret = val
	return b
}

// WithTokenRefreshInterval sets the duration interval for token refresh (config)
func (b *Builder) WithTokenRefreshInterval(val time.Duration) *Builder {
	b.config.TokenRefreshInterval = val
	return b
}

// WithTokenGetInterval sets the duration interval for token initial ack (config)
func (b *Builder) WithTokenGetInterval(val time.Duration) *Builder {
	b.config.TokenGetInterval = val
	return b
}

// WithConfig sets the whole config
func (b *Builder) WithConfig(val *Config) *Builder {
	return b.WithName(val.Name).WithSecret(val.Secret).WithTokenRefreshInterval(val.TokenRefreshInterval).WithTokenGetInterval(val.TokenGetInterval)
}

// Build return client from builder
//
// A zero or negative token interval is replaced by its default value.
func (b *Builder) Build() *Client {

	if b.host == "" {
		panic("Shoreline requires a host to be set")
	}
	if b.httpClient == nil {
		b.httpClient = http.DefaultClient
	}

	config := *b.config
	if config.TokenRefreshInterval <= 0 {
		config.TokenRefreshInterval = defaultTokenRefreshInterval
	}
	if config.TokenGetInterval <= 0 {
		config.TokenGetInterval = defaultTokenGetInterval
	}

	ctx, cancel := context.WithCancel(context.Background())
	return &Client{
		httpClient: b.httpClient,
		host:       b.host,
		config:     &config,
		ctx:        ctx,
		cancel:     cancel,
	}
}

// NewShorelineClientFromEnv read the config from the environment variables
//
// Unset or invalid token intervals keep their default value.
func NewShorelineClientFromEnv(httpClient *http.Client) *Client {
	builder := NewShorelineClientBuilder().
		WithHost(os.Getenv("SHORELINE_HOST")).
		WithHTTPClient(httpClient).
		WithName(os.Getenv("SERVICE_NAME")).
		WithSecret(os.Getenv("SERVER_SECRET"))
	if duration, ok := durationFromEnv("SHORELINE_TOKEN_REFRESH_INTERVAL"); ok {
		builder.WithTokenRefreshInterval(duration)
	}
	if duration, ok := durationFromEnv("SHORELINE_TOKEN_GET_INTERVAL"); ok {
		builder.WithTokenGetInterval(duration)
	}
	return builder.Build()
}

// durationFromEnv returns the positive duration held by the environment variable name.
// It returns false when the variable is unset, empty or invalid, so the caller keeps its default value.
func durationFromEnv(name string) (time.Duration, bool) {
	value, found := os.LookupEnv(name)
	if !found || value == "" {
		return 0, false
	}
	duration, err := time.ParseDuration(value)
	if err != nil || duration <= 0 {
		log.Warnf("Ignoring invalid duration [%s] for %s, using the default value", value, name)
		return 0, false
	}
	return duration, true
}

func (client *Client) getHost() (*url.URL, error) {
	if client.host == "" {
		return nil, errors.New("No client host defined")
	}
	theURL, err := url.Parse(client.host)
	if err != nil {
		return nil, fmt.Errorf("Unable to parse urlString[%s]: %w", client.host, err)
	}
	return theURL, nil
}

// Start starts the client and makes it ready for us.  This must be done before using any of the functionality
// that requires a server token.
// It returns an error if the client has already been closed.
func (client *Client) Start() error {
	if client.config.Name == "" {
		panic("shorelineClient requires a name to be set")
	}
	if client.config.Secret == "" {
		panic("shorelineClient requires a secret to be set")
	}
	// Register with the lifecycle before the initial login, under the same lock Close uses to set closed,
	// so that Close either waits for the whole startup or Start sees the client is closed.
	client.mut.Lock()
	if client.closed {
		client.mut.Unlock()
		return blperr.New(serverAuthErrorKind, "shoreline client is closed")
	}
	client.wg.Add(1)
	client.mut.Unlock()

	hasToken := true
	if err := client.serverLogin(); err != nil {
		log.Printf("Error on initial server token acquisition, [%v]", err)
		hasToken = false
	}
	go client.tokenLoop(hasToken)
	return nil
}

// tokenLoop keeps the server token up to date until Close is called.
// While no token has been acquired, or after a failed refresh, it retries every TokenGetInterval.
// Otherwise it refreshes the token every TokenRefreshInterval.
func (client *Client) tokenLoop(hasToken bool) {
	defer client.wg.Done()
	var attempts int64
	for {
		wait := client.config.TokenRefreshInterval
		if !hasToken {
			wait = client.config.TokenGetInterval
		}
		timer := time.NewTimer(wait)
		select {
		case <-client.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}

		if err := client.serverLogin(); err != nil {
			if client.ctx.Err() != nil {
				// Close was called while the request was in flight
				return
			}
			attempts++
			hasToken = false
			log.Printf("Error when getting server token (attempt %v). Error: %v", attempts, err)
			continue
		}
		if attempts > 0 {
			log.Printf("Server token acquired successfully after %v attempts", attempts)
		}
		attempts = 0
		hasToken = true
	}
}

// Close stops the token loop, aborts any in-flight token request and clears the token.
// It can be called several times, and without a previous call to Start.
// If Start is in progress, Close waits for it to finish.
func (client *Client) Close() {
	client.mut.Lock()
	client.closed = true
	client.mut.Unlock()
	client.cancel()
	client.wg.Wait()
	client.mut.Lock()
	defer client.mut.Unlock()
	client.serverToken = ""
}

// serverLogin issues a request to the server for a login, using the stored
// secret that was passed in on the creation of the client object. If
// successful, it stores the returned token in ServerToken.
func (client *Client) serverLogin() error {
	if client.config.Name == "" {
		panic("shorelineClient requires a name to be set")
	}
	if client.config.Secret == "" {
		panic("shorelineClient requires a secret to be set")
	}
	host, err := client.getHost()
	if err != nil {
		return blperr.Newf(serverAuthErrorKind, "Failure to obtain a server token. Error = %s", err)
	}

	host.Path = path.Join(host.Path, "serverlogin")

	ctx, cancel := context.WithTimeout(client.ctx, serverLoginTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, host.String(), nil)
	if err != nil {
		return blperr.Newf(serverAuthErrorKind, "Failure to obtain a server token. Error = %s", err)
	}
	req.Header.Add("x-tidepool-server-name", client.config.Name)
	req.Header.Add("x-tidepool-server-secret", client.config.Secret)

	res, err := client.httpClient.Do(req)
	if err != nil {
		return blperr.Newf(serverAuthErrorKind, "Failure to obtain a server token. Error = %s", err)
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return &status.StatusError{
			Status: status.NewStatusf(res.StatusCode, "Unknown response code from service[%s]", req.URL),
		}
	}
	token := res.Header.Get(request.LegacyTokenHeader)
	if token == "" {
		return blperr.Newf(serverAuthErrorKind, "No server token in the response from service[%s]", req.URL)
	}

	client.mut.Lock()
	defer client.mut.Unlock()
	if client.ctx.Err() != nil {
		// Close was called while the request was in flight: do not bring back a token it cleared
		return blperr.New(serverAuthErrorKind, "shoreline client is closed")
	}
	client.serverToken = token

	return nil
}

// Return a valid service token
func (client *Client) TokenProvide() string {
	client.mut.Lock()
	defer client.mut.Unlock()

	return client.serverToken
}
