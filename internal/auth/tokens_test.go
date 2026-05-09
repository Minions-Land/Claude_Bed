package auth

import "testing"

func TestIssueAndVerify(t *testing.T) {
	r := NewRegistry()
	tok, devID, err := r.Issue("mjm's iPhone")
	if err != nil {
		t.Fatal(err)
	}
	if len(tok) < 32 {
		t.Errorf("token too short: %d", len(tok))
	}
	got, ok := r.Verify(tok)
	if !ok {
		t.Fatal("verify should accept issued token")
	}
	if got.ID != devID {
		t.Errorf("device id mismatch")
	}

	if _, ok := r.Verify("bogus"); ok {
		t.Error("bogus token accepted")
	}
}

func TestRevoke(t *testing.T) {
	r := NewRegistry()
	tok, id, _ := r.Issue("x")
	if ok := r.Revoke(id); !ok {
		t.Fatal("revoke should succeed")
	}
	if _, ok := r.Verify(tok); ok {
		t.Error("revoked token still verifies")
	}
}
