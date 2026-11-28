package voice

import (
	"testing"

	"github.com/coder/websocket"
)

// archiveUpstream is a service that answers each typed line with a caption of the user's and a reply of its own.
func archiveUpstream(t *testing.T, caption, reply string) *fakeUpstream {
	return newFakeUpstream(t, func(u *fakeUpstream, c *websocket.Conn, f map[string]any) {
		switch f["type"] {
		case "session.start":
			u.send(c, map[string]any{"type": "session.started", "session": map[string]any{}})
		case "session.commentary.append":
			if f["delegation_id"] != nil || f["event_id"] != nil {
				return
			}
			u.send(c, map[string]any{"type": "session.input_transcript.delta", "delta": caption})
			u.send(c, map[string]any{"type": "session.output_transcript.delta", "delta": reply})
		}
	})
}

// The package's first version writes no call archive (archive.go): with archive_machine set, a call's lines are kept
// nowhere, and the hub's file routes (closed to every extension token) are never asked. The settings stay, so an
// upgrade and a rollback keep them.
func TestNoArchiveIsWrittenYet(t *testing.T) {
	const (
		typed   = "zebra-typed-41 what is on today"
		caption = "zebra-caption-52 and tomorrow"
		reply   = "ocelot-reply-13 a meeting at three"
	)
	hub := agentHub(t)
	up := archiveUpstream(t, caption, reply)
	cfg := Config{ArchiveMachine: "mac", ArchiveDir: "~/PersonaCalls",
		Providers: []Provider{{ID: "rt", URL: up.url(), Models: []string{"m1"}, Tools: new(true)}}}
	pl := testPlugin(t, cfg, hub.server(t))
	logs := captureLog(t, pl)
	a := dialApp(t, pl, boundStart("a1", nil))
	a.until(ofType("ready"))
	a.send(map[string]any{"type": "text", "text": typed})
	a.until(func(f map[string]any) bool {
		return f["type"] == "transcript" && f["role"] == "assistant" && f["text"] == reply
	})
	pl.open.Range(func(k, _ any) bool {
		c := k.(*conversation)
		c.mu.Lock()
		defer c.mu.Unlock()
		if len(c.kept) != 0 {
			t.Errorf("the call kept %d lines for an archive", len(c.kept))
		}
		return true
	})
	_ = a.c.Close(websocket.StatusNormalClosure, "bye")
	logs.wait("call 1: conversation closed")
	if got := hub.otherRoutes(); len(got) != 0 {
		t.Fatalf("asked the hub %v", got)
	}
	if pl.cfg.ArchiveMachine != "mac" || pl.cfg.ArchiveDir != "~/PersonaCalls" {
		t.Fatalf("the archive settings were not kept: %+v", pl.cfg)
	}
}
