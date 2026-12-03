package client

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const name = "test"
const secret = "howdy ho, neighbor joe"
const TOKEN = "this is a token"

func TestStart(t *testing.T) {
	srvr := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/serverlogin":
			if nam := req.Header.Get("x-tidepool-server-name"); nam != name {
				t.Errorf("Bad value for name[%v]", nam)
			}

			if sec := req.Header.Get("x-tidepool-server-secret"); sec != secret {
				t.Errorf("Bad secret value[%v]", sec)
			}

			res.Header().Set("x-tidepool-session-token", TOKEN)
		default:
			t.Errorf("Unknown path[%s]", req.URL.Path)
		}
	}))
	defer srvr.Close()

	shorelineClient := NewShorelineClientBuilder().
		WithHost(srvr.URL).
		WithName("test").
		WithSecret("howdy ho, neighbor joe").
		WithTokenRefreshInterval(10 * time.Minute).
		WithTokenGetInterval(30 * time.Second).
		Build()

	err := shorelineClient.Start()
	t.Logf("Client built started")
	if err != nil {
		t.Errorf("Failed start with error[%v]", err)
	}
	if tok := shorelineClient.TokenProvide(); tok != TOKEN {
		t.Errorf("Unexpected token[%s]", tok)
	}

	<-time.After(100 * time.Millisecond)
	shorelineClient.Close()
}

func TestClient(t *testing.T) {
	attempts := 0
	srvr := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/serverlogin":
			if attempts < 3 {
				http.Error(res, http.StatusText(http.StatusNotFound), http.StatusNotFound)
			} else {
				res.Header().Set("x-tidepool-session-token", TOKEN)
			}
			attempts++
		default:
			t.Errorf("Unknown path[%s]", req.URL.Path)
		}
	}))
	defer srvr.Close()

	shorelineClient := NewShorelineClientBuilder().
		WithHost(srvr.URL).
		WithName("test").
		WithSecret("howdy ho, neighbor joe").
		WithTokenGetInterval(500 * time.Millisecond).
		Build()

	err := shorelineClient.Start()
	if err != nil {
		t.Errorf("Failed start with error[%v]", err)
	}
	defer shorelineClient.Close()
	time.Sleep(2 * time.Second)
	if shorelineClient.TokenProvide() != TOKEN {
		t.Errorf("Error on server token acquirement[%v]", err)
	}
}

func newTestClient(host string) *Client {
	return NewShorelineClientBuilder().
		WithHost(host).
		WithName(name).
		WithSecret(secret).
		WithTokenGetInterval(10 * time.Millisecond).
		Build()
}

// closeWithin fails the test if Close does not return within the given duration
func closeWithin(t *testing.T, shorelineClient *Client, duration time.Duration) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		shorelineClient.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(duration):
		t.Fatalf("Close did not return within %v", duration)
	}
}

func TestCloseWhileAcquiringToken(t *testing.T) {
	srvr := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		http.Error(res, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
	}))
	defer srvr.Close()

	shorelineClient := newTestClient(srvr.URL)
	if err := shorelineClient.Start(); err != nil {
		t.Fatalf("Failed start with error[%v]", err)
	}
	// let the loop retry a few times
	time.Sleep(50 * time.Millisecond)
	closeWithin(t, shorelineClient, time.Second)
}

func TestCloseAfterFailedRefresh(t *testing.T) {
	var calls atomic.Int32
	srvr := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		if calls.Add(1) == 1 {
			res.Header().Set("x-tidepool-session-token", TOKEN)
			return
		}
		http.Error(res, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
	}))
	defer srvr.Close()

	shorelineClient := NewShorelineClientBuilder().
		WithHost(srvr.URL).
		WithName(name).
		WithSecret(secret).
		WithTokenRefreshInterval(10 * time.Millisecond).
		WithTokenGetInterval(10 * time.Millisecond).
		Build()
	if err := shorelineClient.Start(); err != nil {
		t.Fatalf("Failed start with error[%v]", err)
	}
	if tok := shorelineClient.TokenProvide(); tok != TOKEN {
		t.Fatalf("Unexpected token[%s]", tok)
	}
	// let the refresh fail and the loop retry a few times
	time.Sleep(50 * time.Millisecond)
	if calls.Load() < 3 {
		t.Fatalf("Expected the refresh to be retried, got %d calls", calls.Load())
	}
	closeWithin(t, shorelineClient, time.Second)
	if tok := shorelineClient.TokenProvide(); tok != "" {
		t.Errorf("Expected the token to be cleared, got [%s]", tok)
	}
}

func TestCloseWithoutStartAndTwice(t *testing.T) {
	shorelineClient := newTestClient("http://localhost")
	closeWithin(t, shorelineClient, time.Second)
	closeWithin(t, shorelineClient, time.Second)
}

func TestCloseAbortsInFlightRequest(t *testing.T) {
	var calls atomic.Int32
	started := make(chan struct{}, 1)
	srvr := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(res, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
			return
		}
		select {
		case started <- struct{}{}:
		default:
		}
		// hang until the client gives up
		<-req.Context().Done()
	}))
	defer srvr.Close()

	shorelineClient := newTestClient(srvr.URL)
	if err := shorelineClient.Start(); err != nil {
		t.Fatalf("Failed start with error[%v]", err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("The token loop did not retry the login")
	}
	closeWithin(t, shorelineClient, time.Second)
}

// blockingTransport holds the first request until release is closed, then answers it with a token,
// whatever the state of the request context: it reproduces a response received just before Close.
type blockingTransport struct {
	inFlight chan struct{}
	release  chan struct{}
	calls    atomic.Int32
}

func (b *blockingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if b.calls.Add(1) == 1 {
		close(b.inFlight)
		<-b.release
	}
	header := http.Header{}
	header.Set("x-tidepool-session-token", TOKEN)
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     header,
		Body:       http.NoBody,
		Request:    req,
	}, nil
}

func TestCloseWaitsForInitialLogin(t *testing.T) {
	transport := &blockingTransport{inFlight: make(chan struct{}), release: make(chan struct{})}
	shorelineClient := NewShorelineClientBuilder().
		WithHost("http://shoreline.test").
		WithHTTPClient(&http.Client{Transport: transport}).
		WithName(name).
		WithSecret(secret).
		Build()

	startDone := make(chan error, 1)
	go func() { startDone <- shorelineClient.Start() }()
	select {
	case <-transport.inFlight:
	case <-time.After(time.Second):
		t.Fatal("The initial login was not issued")
	}

	closeDone := make(chan struct{})
	go func() {
		shorelineClient.Close()
		close(closeDone)
	}()
	// wait for Close to cancel the client, then check it is blocked by the initial login
	deadline := time.Now().Add(time.Second)
	for shorelineClient.ctx.Err() == nil {
		if time.Now().After(deadline) {
			t.Fatal("Close did not cancel the client")
		}
		time.Sleep(time.Millisecond)
	}
	select {
	case <-closeDone:
		t.Fatal("Close returned while the initial login was in flight")
	case <-time.After(50 * time.Millisecond):
	}

	close(transport.release)
	select {
	case err := <-startDone:
		if err != nil {
			t.Errorf("Failed start with error[%v]", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Start did not return")
	}
	select {
	case <-closeDone:
	case <-time.After(time.Second):
		t.Fatal("Close did not return after Start")
	}
	if tok := shorelineClient.TokenProvide(); tok != "" {
		t.Errorf("Expected no token after Close, got [%s]", tok)
	}
	if calls := transport.calls.Load(); calls != 1 {
		t.Errorf("Expected only the initial login, got %d calls", calls)
	}
}

func TestStartAfterClose(t *testing.T) {
	transport := &blockingTransport{inFlight: make(chan struct{}), release: make(chan struct{})}
	shorelineClient := NewShorelineClientBuilder().
		WithHost("http://shoreline.test").
		WithHTTPClient(&http.Client{Transport: transport}).
		WithName(name).
		WithSecret(secret).
		Build()
	closeWithin(t, shorelineClient, time.Second)

	if err := shorelineClient.Start(); err == nil {
		t.Error("Expected Start to fail on a closed client")
	}
	if calls := transport.calls.Load(); calls != 0 {
		t.Errorf("Expected no login on a closed client, got %d calls", calls)
	}
	if tok := shorelineClient.TokenProvide(); tok != "" {
		t.Errorf("Expected no token, got [%s]", tok)
	}
	closeWithin(t, shorelineClient, time.Second)
}

func TestBuildReplacesZeroIntervalsWithDefaults(t *testing.T) {
	shorelineClient := NewShorelineClientBuilder().
		WithHost("http://localhost").
		WithTokenRefreshInterval(0).
		WithTokenGetInterval(0).
		Build()

	if got := shorelineClient.config.TokenRefreshInterval; got != defaultTokenRefreshInterval {
		t.Errorf("Unexpected refresh interval[%v]", got)
	}
	if got := shorelineClient.config.TokenGetInterval; got != defaultTokenGetInterval {
		t.Errorf("Unexpected get interval[%v]", got)
	}
}

func TestNewShorelineClientFromEnv(t *testing.T) {
	tests := []struct {
		name            string
		refreshInterval string
		getInterval     string
		expectedRefresh time.Duration
		expectedGet     time.Duration
	}{
		{name: "unset values use defaults", refreshInterval: "", getInterval: "", expectedRefresh: defaultTokenRefreshInterval, expectedGet: defaultTokenGetInterval},
		{name: "invalid values use defaults", refreshInterval: "not-a-duration", getInterval: "-5s", expectedRefresh: defaultTokenRefreshInterval, expectedGet: defaultTokenGetInterval},
		{name: "valid values are used", refreshInterval: "1h", getInterval: "5s", expectedRefresh: time.Hour, expectedGet: 5 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("SHORELINE_HOST", "http://localhost")
			t.Setenv("SHORELINE_TOKEN_REFRESH_INTERVAL", tt.refreshInterval)
			t.Setenv("SHORELINE_TOKEN_GET_INTERVAL", tt.getInterval)

			shorelineClient := NewShorelineClientFromEnv(nil)

			if got := shorelineClient.config.TokenRefreshInterval; got != tt.expectedRefresh {
				t.Errorf("Unexpected refresh interval[%v], expected [%v]", got, tt.expectedRefresh)
			}
			if got := shorelineClient.config.TokenGetInterval; got != tt.expectedGet {
				t.Errorf("Unexpected get interval[%v], expected [%v]", got, tt.expectedGet)
			}
		})
	}
}

func TestStartWithInvalidHostDoesNotPanic(t *testing.T) {
	shorelineClient := newTestClient("http://[::1")
	if err := shorelineClient.Start(); err != nil {
		t.Fatalf("Failed start with error[%v]", err)
	}
	// let the loop retry a few times
	time.Sleep(50 * time.Millisecond)
	closeWithin(t, shorelineClient, time.Second)
}

func TestServerLoginWithoutTokenFails(t *testing.T) {
	srvr := httptest.NewServer(http.HandlerFunc(func(res http.ResponseWriter, req *http.Request) {
		res.WriteHeader(http.StatusOK)
	}))
	defer srvr.Close()

	shorelineClient := newTestClient(srvr.URL)
	defer shorelineClient.Close()

	if err := shorelineClient.serverLogin(); err == nil {
		t.Error("Expected an error when the response holds no token")
	}
	if tok := shorelineClient.TokenProvide(); tok != "" {
		t.Errorf("Unexpected token[%s]", tok)
	}
}
