package config

import "testing"

func TestFirebaseCredentials(t *testing.T) {
	if got := firebaseCredentials("  "); got != nil {
		t.Fatalf("blank value = %q, want nil", got)
	}
	key := `{"type":"service_account","client_email":"a@b.iam.gserviceaccount.com","private_key":"-----BEGIN PRIVATE KEY-----\nx\n-----END PRIVATE KEY-----\n"}`
	if got := firebaseCredentials(key); string(got) != key {
		t.Fatalf("valid key not returned as is")
	}
}
