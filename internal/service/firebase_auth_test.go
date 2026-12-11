package service

import (
	"errors"
	"firebase.google.com/go/v4/auth"
	"testing"
)

func TestFirebaseIdentityRequiresGoogleAndVerifiedEmail(t *testing.T) {
	token := &auth.Token{UID: "uid", Firebase: auth.FirebaseInfo{SignInProvider: "google.com"}, Claims: map[string]interface{}{"email": "a@gmail.com", "email_verified": true, "name": "A"}}
	id, err := firebaseIdentity(token)
	if err != nil || id.Email != "a@gmail.com" || !id.EmailVerified {
		t.Fatalf("identity=%+v err=%v", id, err)
	}
	token.Firebase.SignInProvider = "anonymous"
	if _, err := firebaseIdentity(token); !errors.Is(err, ErrInvalidOAuthToken) {
		t.Fatalf("provider: %v", err)
	}
	token.Firebase.SignInProvider = "google.com"
	token.Claims["email_verified"] = false
	if _, err := firebaseIdentity(token); !errors.Is(err, ErrOAuthNoEmail) {
		t.Fatalf("email: %v", err)
	}
}

func TestFirebaseIdentityRejectsNonGmail(t *testing.T) {
	token := &auth.Token{UID: "uid", Firebase: auth.FirebaseInfo{SignInProvider: "google.com"}, Claims: map[string]interface{}{"email": "owner@example.com", "email_verified": true}}
	if _, err := firebaseIdentity(token); !errors.Is(err, ErrOAuthEmailNeedsVerification) {
		t.Fatalf("got %v", err)
	}
}

func TestFirebaseIdentityPasswordRequiresVerifiedEmail(t *testing.T) {
	token := &auth.Token{UID: "uid", Firebase: auth.FirebaseInfo{SignInProvider: "password"}, Claims: map[string]interface{}{"email": "owner@gmail.com", "email_verified": false}}
	if _, err := firebaseIdentity(token); !errors.Is(err, ErrOAuthNoEmail) {
		t.Fatalf("unverified: %v", err)
	}
	token.Claims["email_verified"] = true
	if id, err := firebaseIdentity(token); err != nil || id.Email != "owner@gmail.com" {
		t.Fatalf("verified: %+v %v", id, err)
	}
}

func TestFirebaseIdentityRejectsLinkedGoogleWithNonGmail(t *testing.T) {
	token := &auth.Token{UID: "uid", Firebase: auth.FirebaseInfo{SignInProvider: "password", Identities: map[string]interface{}{"google.com": []string{"google-id"}}}, Claims: map[string]interface{}{"email": "owner@example.com", "email_verified": true}}
	if _, err := firebaseIdentity(token); !errors.Is(err, ErrOAuthEmailNeedsVerification) {
		t.Fatalf("got %v", err)
	}
}

func TestFirebaseIdentityRejectsUnlinkedGoogleClaim(t *testing.T) {
	token := &auth.Token{UID: "uid", Firebase: auth.FirebaseInfo{SignInProvider: "password", Identities: map[string]interface{}{"email": []string{"owner@example.com"}}}, Claims: map[string]interface{}{"email": "owner@example.com", "email_verified": true}}
	if _, err := firebaseIdentity(token); !errors.Is(err, ErrOAuthEmailNeedsVerification) {
		t.Fatalf("got %v", err)
	}
}
