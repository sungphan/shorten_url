package service

import (
	"context"
	"strings"
	"sync"

	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/auth"
	"google.golang.org/api/option"
)

type OAuthIdentity struct {
	Email         string
	EmailVerified bool
	Name          string
	AvatarURL     string
	Provider      string
	ExpiresAt     int64
}
type IdentityVerifier interface {
	Verify(context.Context, string) (*OAuthIdentity, error)
}

type FirebaseVerifier struct {
	projectID string
	// credentialsJSON is a service account key. Empty means Application
	// Default Credentials, which Google Cloud (Cloud Run) provides by itself.
	credentialsJSON []byte
	mu              sync.Mutex
	client          *auth.Client
}

func NewFirebaseVerifier(projectID string, credentialsJSON []byte) *FirebaseVerifier {
	return &FirebaseVerifier{projectID: projectID, credentialsJSON: credentialsJSON}
}
func (v *FirebaseVerifier) Verify(ctx context.Context, idToken string) (*OAuthIdentity, error) {
	v.mu.Lock()
	if v.client == nil {
		var opts []option.ClientOption
		if len(v.credentialsJSON) > 0 {
			opts = append(opts, option.WithAuthCredentialsJSON(option.ServiceAccount, v.credentialsJSON))
		}
		app, err := firebase.NewApp(ctx, &firebase.Config{ProjectID: v.projectID}, opts...)
		if err != nil {
			v.mu.Unlock()
			return nil, err
		}
		client, err := app.Auth(ctx)
		if err != nil {
			v.mu.Unlock()
			return nil, err
		}
		v.client = client
	}
	client := v.client
	v.mu.Unlock()

	token, err := client.VerifyIDTokenAndCheckRevoked(ctx, idToken)
	if err != nil {
		if auth.IsIDTokenInvalid(err) || auth.IsIDTokenExpired(err) || auth.IsIDTokenRevoked(err) || auth.IsUserDisabled(err) || auth.IsUserNotFound(err) {
			return nil, ErrInvalidOAuthToken
		}
		return nil, err
	}
	return firebaseIdentity(token)
}
func firebaseIdentity(token *auth.Token) (*OAuthIdentity, error) {
	if token == nil || token.UID == "" || (token.Firebase.SignInProvider != "google.com" && token.Firebase.SignInProvider != "password") {
		return nil, ErrInvalidOAuthToken
	}
	email, _ := token.Claims["email"].(string)
	verified, _ := token.Claims["email_verified"].(bool)
	if email == "" || !verified {
		return nil, ErrOAuthNoEmail
	}
	// shortcut: non-Gmail addresses require independent email proof, add it before accepting them.
	if !strings.HasSuffix(strings.ToLower(strings.TrimSpace(email)), "@gmail.com") {
		return nil, ErrOAuthEmailNeedsVerification
	}
	name, _ := token.Claims["name"].(string)
	avatar, _ := token.Claims["picture"].(string)
	return &OAuthIdentity{Email: email, EmailVerified: true, Name: name, AvatarURL: avatar, Provider: token.Firebase.SignInProvider, ExpiresAt: token.Expires}, nil
}
