package tgauth

import (
	"context"
	"strings"
	"testing"

	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tgerr"
)

func TestSetCredentialsValidation(t *testing.T) {
	mgr := NewManager(context.Background(), t.TempDir(), 0, "")
	if st := mgr.GetStatus(); st.State != StateNeedsCredentials {
		t.Fatalf("expected NeedsCredentials, got %s", st.State)
	}
	if err := mgr.SetCredentials(0, ""); err == nil {
		t.Fatal("expected error for invalid credentials")
	}
}

func TestSetHumanErrorMapping(t *testing.T) {
	mgr := NewManager(context.Background(), t.TempDir(), 12345, "hash")

	mgr.setHumanError(&tgerr.Error{Code: 420, Message: "FLOOD_WAIT_30", Type: "FLOOD_WAIT", Argument: 30})
	st := mgr.GetStatus()
	if st.State != StateFloodWait || st.FloodWaitSec != 30 {
		t.Fatalf("expected FloodWait 30s, got %+v", st)
	}

	mgr.setHumanError(&tgerr.Error{Code: 401, Message: "SESSION_REVOKED", Type: "SESSION_REVOKED"})
	st = mgr.GetStatus()
	if st.State != StateDisconnected || !strings.Contains(st.Message, "Session expired") {
		t.Fatalf("expected Disconnected with session expired message, got %+v", st)
	}

	mgr.setHumanError(&tgerr.Error{Code: 400, Message: "PHONE_CODE_EXPIRED", Type: "PHONE_CODE_EXPIRED"})
	st = mgr.GetStatus()
	if st.State != StateAwaitingPhone {
		t.Fatalf("expected AwaitingPhone, got %s", st.State)
	}

	mgr.setHumanError(&tgerr.Error{Code: 400, Message: "PASSWORD_HASH_INVALID", Type: "PASSWORD_HASH_INVALID"})
	st = mgr.GetStatus()
	if !strings.Contains(st.Error, "Incorrect 2FA password") {
		t.Fatalf("expected 2FA error message, got %q", st.Error)
	}
}

func TestIsPasswordNeeded(t *testing.T) {
	if !isPasswordNeeded(auth.ErrPasswordAuthNeeded) {
		t.Fatal("expected ErrPasswordAuthNeeded to be detected")
	}
	if !isPasswordNeeded(&tgerr.Error{Code: 401, Type: "SESSION_PASSWORD_NEEDED", Message: "SESSION_PASSWORD_NEEDED"}) {
		t.Fatal("expected SESSION_PASSWORD_NEEDED RPC error to be detected")
	}
}
