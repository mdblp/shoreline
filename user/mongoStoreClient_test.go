package user

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/sirupsen/logrus/hooks/test"

	"github.com/mdblp/go-db/v3/mongo"

	"github.com/mdblp/shoreline/token"
)

func mgoTestSetup() (*Client, error) {
	// testing against mongodb://127.0.0.1/user_test
	var testingConfig = &mongo.Config{}
	testingConfig.FromEnv()
	if testingConfig.Database == "" {
		os.Setenv("BLP_STORE_ADDRESSES", "localhost:27018")
		os.Setenv("BLP_STORE_DATABASE", "user_test")
		testingConfig.FromEnv()
	}
	if _, exist := os.LookupEnv("BLP_STORE_ADDRESSES"); exist {
		// if mongo connexion information is provided via env var
		testingConfig.FromEnv()
	}
	var logger, _ = test.NewNullLogger()

	mc, _ := NewStore(testingConfig, logger)
	mc.Start()
	mc.WaitUntilStarted()

	//just drop and don't worry about any errors
	mgoUsersCollection(mc).Drop(context.TODO())
	mgoDirtyCollection(mc).Drop(context.TODO())

	return mc, nil
}

func TestMongoStoreUserOperations(t *testing.T) {

	var (
		usernameOriginal     = "Test@foo.bar"
		usernameOther        = "other@foo.bar"
		original_user_detail = &User{Username: usernameOriginal, Emails: []string{usernameOriginal}, Roles: []string{"caregiver"}}
		other_user_detail    = &User{Username: usernameOther, Emails: original_user_detail.Emails}
		user                 = &User{Id: "someId1234", Username: usernameOriginal, Emails: []string{usernameOriginal}, Roles: []string{"caregiver"}}
	)

	const tests_fake_salt = "some fake salt for the tests"

	mc, err := mgoTestSetup()
	if err != nil {
		t.Fatalf("we initialise the test store %s", err.Error())
	}

	/*
	 * THE TESTS
	 */
	ctx := context.Background()
	if err := mc.UpsertUser(ctx, user); err != nil {
		t.Fatalf("we could not upsert the user %v", err)
	}

	/*
	 * Find by Username
	 */

	toFindByOriginalName := &User{Username: user.Username}

	if found, err := mc.FindUsers(ctx, toFindByOriginalName); err != nil {
		t.Fatalf("we could not find the the user by name: err[%v]", err)
	} else {
		if len(found) > 0 && found[0].Username != toFindByOriginalName.Username && found[0].Username != original_user_detail.Username {
			t.Fatalf("the user we found doesn't match what we asked for %v", found)
		}
	}
	//UPPER CASE
	byUpperName := &User{Username: strings.ToUpper(user.Username)}

	if found, err := mc.FindUsers(ctx, byUpperName); err != nil {
		t.Fatalf("we could not find the the user by name: err[%v]", err)
	} else {
		if len(found) == 0 {
			t.Fatal("No users were found for ", byUpperName.Username)
		} else if strings.ToUpper(found[0].Username) != byUpperName.Username {
			t.Fatalf("the user we found doesn't match what we asked for %v", found)
		}
	}
	//lower case
	byLowerName := &User{Username: strings.ToLower(user.Username)}

	if found, err := mc.FindUsers(ctx, byLowerName); err != nil {
		t.Fatalf("we could not find the the user by name: err[%v]", err)
	} else {
		if len(found) == 0 {
			t.Fatal("No users were found for ", byLowerName.Username)
		} else if strings.ToLower(found[0].Username) != byLowerName.Username {
			t.Fatalf("the user we found doesn't match what we asked for %v", found)
		}
	}

	//Do an update
	user.Username = "test user updated"

	if err := mc.UpsertUser(ctx, user); err != nil {
		t.Fatalf("we could not update the user %v", err)
	}

	//By Username
	toFindByName := &User{Username: user.Username}

	if found, err := mc.FindUsers(ctx, toFindByName); err != nil {
		t.Fatalf("we could not find the the user by name: err[%v]", err)
	} else {
		if len(found) != 1 {
			t.Logf("results: %v ", found)
			t.Fatalf("there should only be 1 match be we found %v", len(found))
		}
		if found[0].Username != toFindByName.Username {
			t.Fatalf("the user we found doesn't match what we asked for %v", found)
		}
	}

	/*
	 * Find by Email
	 */

	//By Email
	byEmails := &User{Emails: user.Emails}

	if found, err := mc.FindUsers(ctx, byEmails); err != nil {
		t.Fatalf("we could not find the the user by emails %v", byEmails)
	} else {
		if len(found) != 1 {
			t.Logf("results: %v ", found)
			t.Fatalf("there should only be 1 match be we found %v", len(found))
		}
		if found[0].Emails[0] != byEmails.Emails[0] {
			t.Fatalf("the user we found doesn't match what we asked for %v", found)
		}
	}

	//By Id
	toFindById := &User{Id: user.Id}

	if result, err := mc.FindUsers(ctx, toFindById); err != nil {
		t.Fatalf("we could not find the the user by id err[%v]", err)
	} else {
		if len(result) != 1 {
			t.Fatalf("no user found by id")
		}
		if result[0].Id != toFindById.Id {
			t.Fatalf("the user we found doesn't match what we asked for %v", result[0])
		}
	}

	if found, err := mc.FindUser(ctx, toFindById); err != nil {
		t.Fatalf("we could not find the the user by id err[%v]", err)
	} else {
		if found.Id != toFindById.Id {
			t.Fatalf("the user we found doesn't match what we asked for %v", found)
		}
	}

	//Find many By Email - user and userTwo have the same emails addresses
	if err := mc.UpsertUser(ctx, other_user_detail); err != nil {
		t.Fatalf("we could not upsert the user %v", err)
	}

	toMultipleByEmails := &User{Emails: user.Emails}

	if found, err := mc.FindUsers(ctx, toMultipleByEmails); err != nil {
		t.Fatalf("we could not find the the users by emails %v", toMultipleByEmails)
	} else if len(found) != 2 {
		t.Logf("results: %v ", found)
		t.Fatalf("there should be 2 match's be we found %v", len(found))
	}

}

func TestMongoStoreTokenOperations(t *testing.T) {

	testing_token_data := &token.TokenData{UserId: "2341", IsServer: true, DurationSecs: 3600}
	testing_token_config := token.TokenConfig{DurationSecs: 1200, Secret: "some secret for the tests"}

	ctx := context.Background()
	mc, err := mgoTestSetup()
	if err != nil {
		t.Fatalf("we initialise the test store %s", err.Error())
	}

	/*
	 * THE TESTS
	 */
	sessionToken, _ := token.CreateSessionToken(
		testing_token_data,
		testing_token_config,
	)

	if err := mc.AddToken(ctx, sessionToken); err != nil {
		t.Fatalf("we could not save the token %v", err)
	}

	if foundToken, err := mc.FindTokenByID(ctx, sessionToken.ID); err == nil {
		if foundToken.ID == "" {
			t.Fatalf("the token string isn't included %v", foundToken)
		}
		if foundToken.Time == 0 {
			t.Fatalf("the time wasn't included %v", foundToken)
		}
	} else {
		t.Fatalf("no token was returned when it should have been - err[%v]", err)
	}

	if err := mc.RemoveTokenByID(ctx, sessionToken.ID); err != nil {
		t.Fatalf("we could not remove the token %v", err)
	}

	if token, err := mc.FindTokenByID(ctx, sessionToken.ID); err == nil {
		if token != nil {
			t.Fatalf("the token has been removed so we shouldn't find it %v", token)
		}
	}

}
