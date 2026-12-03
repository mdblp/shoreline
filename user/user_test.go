package user

import (
	"reflect"
	"testing"
)

func Test_User_Email(t *testing.T) {
	user := &User{Username: "a@z.co"}
	if user.Email() != "a@z.co" {
		t.Fatalf("Email returned incorrect username")
	}
}

func Test_User_Email_Missing(t *testing.T) {
	user := &User{}
	if user.Email() != "" {
		t.Fatalf("Email returned incorrect username")
	}
}
func Test_User_HasRole_Multiple(t *testing.T) {
	user := &User{Roles: []string{"hcp", "other"}}
	if !user.HasRole("hcp") {
		t.Fatalf("HasRole returned false when should have returned true")
	}
	if !user.HasRole("other") {
		t.Fatalf("HasRole returned false when should have returned true")
	}
	if user.HasRole("missing") {
		t.Fatalf("HasRole returned true when should have returned false")
	}
}

func Test_User_HasRole_One(t *testing.T) {
	user := &User{Roles: []string{"hcp"}}
	if !user.HasRole("hcp") {
		t.Fatalf("HasRole returned false when should have returned true")
	}
	if user.HasRole("missing") {
		t.Fatalf("HasRole returned true when should have returned false")
	}
}

func Test_User_HasRole_Empty(t *testing.T) {
	user := &User{Roles: []string{}}
	if user.HasRole("hcp") {
		t.Fatalf("HasRole returned true when should have returned false")
	}
	if user.HasRole("missing") {
		t.Fatalf("HasRole returned true when should have returned false")
	}
}

func Test_User_HasRole_Missing(t *testing.T) {
	user := &User{}
	if user.HasRole("hcp") {
		t.Fatalf("HasRole returned true when should have returned false")
	}
	if user.HasRole("missing") {
		t.Fatalf("HasRole returned true when should have returned false")
	}
}

func Test_User_HashPassword(t *testing.T) {
	user := &User{Id: "123-user-id-you-know-me"}

	if err := user.HashPassword("my pw", "the salt"); err == nil {
		if user.PwHash == "" {
			t.Fatalf("the password should have been hashed")
		}
	} else {
		t.Fatalf("there should not have been an error")
	}
}

func Test_User_HashPassword_WithEmptyParams(t *testing.T) {
	user := &User{Id: "123-user-id-you-know-me"}

	if err := user.HashPassword("", ""); err == nil {
		t.Fatalf("there should be an error when the parameters are not passed")
	}

	if user.PwHash != "" {
		t.Fatalf("there was no password to hash so it should fail")
	}
}

func Test_User_PasswordsMatch_Match(t *testing.T) {
	user := &User{Id: "1234567890"}
	salt := "abc"
	err := user.HashPassword("3th3Hardw0y", salt)
	if err != nil {
		t.Fatalf("Failure hashing password")
	}
	if !user.PasswordsMatch("3th3Hardw0y", salt) {
		t.Fatalf("PasswordsMatch returned false when passwords match")
	}
}

func Test_User_PasswordsMatch_NoMatch_Case(t *testing.T) {
	user := &User{Id: "1234567890"}
	salt := "abc"
	err := user.HashPassword("3th3Hardw0y", salt)
	if err != nil {
		t.Fatalf("Failure hashing password")
	}
	if user.PasswordsMatch("3TH3HARDW0Y", salt) {
		t.Fatalf("PasswordsMatch returned true when passwords do not match")
	}
}

func Test_User_PasswordsMatch_NoMatch_MissingUserPassword(t *testing.T) {
	user := &User{Id: "1234567890"}
	salt := "abc"
	if user.PasswordsMatch("3th3Hardw0y", salt) {
		t.Fatalf("PasswordsMatch returned true when missing salt")
	}
}

func Test_User_PasswordsMatch_NoMatch_MissingQueryPassword(t *testing.T) {
	user := &User{Id: "1234567890"}
	salt := "abc"
	err := user.HashPassword("3th3Hardw0y", salt)
	if err != nil {
		t.Fatalf("Failure hashing password")
	}
	if user.PasswordsMatch("", salt) {
		t.Fatalf("PasswordsMatch returned true when missing query password")
	}
}

func Test_User_PasswordsMatch_NoMatch_MissingSalt(t *testing.T) {
	user := &User{Id: "1234567890"}
	salt := "abc"
	err := user.HashPassword("3th3Hardw0y", salt)
	if err != nil {
		t.Fatalf("Failure hashing password")
	}
	if user.PasswordsMatch("3th3Hardw0y", "") {
		t.Fatalf("PasswordsMatch returned true when missing salt")
	}
}

func Test_User_DeepClone(t *testing.T) {
	user := &User{
		Id:            "1234567890",
		Username:      "a@b.co",
		Emails:        []string{"a@b.co", "c@d.co"},
		Roles:         []string{"hcp"},
		TermsAccepted: "2016-01-01T12:34:56-08:00",
		EmailVerified: true,
		PwHash:        "this-is-the-password-hash",
		Hash:          "this-is-the-hash",
		Private:       map[string]*IdHashPair{"a": {"1", "2"}, "b": {"3", "4"}},
	}
	clonedUser := user.DeepClone()
	if !reflect.DeepEqual(user, clonedUser) {
		t.Fatalf("The clone user is not exactly equal to the original user")
	}
}
