package tools

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/nextlevelbuilder/goclaw/internal/cache"
	"github.com/nextlevelbuilder/goclaw/internal/store"
)

// denyAllPermStore says no sender is a file writer.
type denyAllPermStore struct{}

func (denyAllPermStore) CheckPermission(context.Context, uuid.UUID, string, string, string) (bool, error) {
	return false, nil
}
func (denyAllPermStore) Grant(context.Context, *store.ConfigPermission) error { return nil }
func (denyAllPermStore) Revoke(context.Context, uuid.UUID, string, string, string) error {
	return nil
}
func (denyAllPermStore) List(context.Context, uuid.UUID, string, string) ([]store.ConfigPermission, error) {
	return nil, nil
}
func (denyAllPermStore) ListFileWriters(context.Context, uuid.UUID, string) ([]store.ConfigPermission, error) {
	return nil, nil
}

const testGroupUserID = "group:whatsapp-reski:120363407596968308@g.us"

func newProfileInterceptor(as *stubAgentStore) *ContextFileInterceptor {
	intc := NewContextFileInterceptor(as, "/workspace",
		cache.NewInMemoryCache[[]store.AgentContextFileData](),
		cache.NewInMemoryCache[[]store.AgentContextFileData](),
	)
	intc.SetConfigPermStore(denyAllPermStore{})
	return intc
}

func profileCtx(userID, senderID string) context.Context {
	ctx := store.WithAgentID(context.Background(), uuid.New())
	ctx = store.WithAgentType(ctx, store.AgentTypePredefined)
	ctx = store.WithUserID(ctx, userID)
	if senderID != "" {
		ctx = store.WithSenderID(ctx, senderID)
	}
	return ctx
}

func TestInterceptor_SenderFileWriteGoesToSenderUserRow(t *testing.T) {
	as := &stubAgentStore{}
	intc := newProfileInterceptor(as)

	handled, err := intc.WriteFile(profileCtx(testGroupUserID, "13142650319016@lid|Andi"), "SENDER.md", "- **Name:** Andi")
	if err != nil || !handled {
		t.Fatalf("SENDER.md write: handled=%v err=%v", handled, err)
	}
	if as.lastUserID != "13142650319016@lid" || as.lastFileName != "USER.md" {
		t.Errorf("stored at (%q, %q), want (13142650319016@lid, USER.md)", as.lastUserID, as.lastFileName)
	}
}

func TestInterceptor_SenderFileUnavailableOutsideGroupSender(t *testing.T) {
	cases := map[string]context.Context{
		"group without sender": profileCtx(testGroupUserID, ""),
		"direct message":       profileCtx("13142650319016@lid", "13142650319016@lid"),
	}
	for name, ctx := range cases {
		t.Run(name, func(t *testing.T) {
			as := &stubAgentStore{}
			intc := newProfileInterceptor(as)
			if _, err := intc.WriteFile(ctx, "SENDER.md", "x"); err == nil || !strings.Contains(err.Error(), "SENDER.md is only available") {
				t.Errorf("write err = %v, want SENDER.md unavailable", err)
			}
			if _, _, err := intc.ReadFile(ctx, "SENDER.md"); err == nil {
				t.Error("read succeeded, want SENDER.md unavailable")
			}
			if n := as.setUserCallN.Load(); n != 0 {
				t.Errorf("SetUserContextFile called %d times, want 0", n)
			}
		})
	}
}

func TestInterceptor_SenderFileReadFallsBackToTemplate(t *testing.T) {
	intc := newProfileInterceptor(&stubAgentStore{})
	content, handled, err := intc.ReadFile(profileCtx(testGroupUserID, "13142650319016@lid"), "SENDER.md")
	if err != nil || !handled {
		t.Fatalf("read: handled=%v err=%v", handled, err)
	}
	if !strings.Contains(content, "**Name:**") {
		t.Errorf("content = %q, want the blank USER.md template", content)
	}
}

func TestInterceptor_NonWriterMayWriteGroupProfileButNotSoul(t *testing.T) {
	as := &stubAgentStore{}
	intc := newProfileInterceptor(as)
	ctx := profileCtx(testGroupUserID, "13142650319016@lid")

	if _, err := intc.WriteFile(ctx, "USER.md", "- **Name:** Reski group"); err != nil {
		t.Fatalf("group USER.md write by non-writer: %v", err)
	}
	if as.lastUserID != testGroupUserID {
		t.Errorf("group USER.md stored under %q, want %q", as.lastUserID, testGroupUserID)
	}
	if _, err := intc.WriteFile(ctx, "SOUL.md", "evil"); err == nil || !strings.Contains(err.Error(), "not authorized") {
		t.Errorf("SOUL.md write by non-writer err = %v, want not authorized", err)
	}
}
