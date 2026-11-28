package voice

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	proto "github.com/nwverse/persona-extensions/extensions/voice/internal/hubapi"
	"github.com/nwverse/persona/sdk/go/ext"
	"github.com/nwverse/persona/sdk/go/exttest"
	extwire "github.com/nwverse/persona/sdk/go/wire"
)

// programManifest is the part of the package's manifest (persona-extension.json, one directory up the module) that
// the protocol's host reads: its contributions and permissions.
const programManifest = `{"manifest_version":1,"id":"voice","name":"Voice","version":"1.0.0",
	"engines":{"extension_protocol":1},"runtime":{"http":true,"command":"bin/voice"},
	"permissions":{"hub":["kb.read","agents.read","agents.control","machines.read","assistant.ask"],
		"network":["config:url:http","config:tts_url:http"]},
	"contributes":{"voice":[{"id":"voice","name":"Voice"}],"transcription":[{"id":"gpt-live","name":"GPT-Live"}],
		"events":[{"id":"runs","subscribe":["agent.changed"]}]}}`

// startProgram runs the program as the hub does (Program over the process protocol), initialized with form and the
// key, the hub's address and token and locale; its API is served as on the hub's socket. It returns the protocol's
// host (to send the hub's events), the program and the API's address.
func startProgram(t *testing.T, form string, hubURL, locale string) (*exttest.Host, *server, string) {
	t.Helper()
	var w io.Writer = io.Discard
	if os.Getenv("VOICE_TEST_LOG") != "" {
		w = os.Stderr
	}
	s := newServer(log.New(w, t.Name()+": ", 0))
	prog := s.program("1.0.0", json.RawMessage(programManifest))
	host := exttest.StartWith(t, []byte(programManifest), exttest.Serve(t, prog), func(p *extwire.InitializeParams) {
		p.Config = json.RawMessage(form)
		p.Secrets = map[string]string{"key": "sk-live"}
		p.Hub.URL, p.Hub.Token, p.Hub.Locale = hubURL, "hubtoken", locale
	})
	api := httptest.NewServer(prog.HTTP)
	t.Cleanup(api.Close)
	return host, s, api.URL
}

// The package as the hub runs it, against the stand-ins: its settings, key, hub token and language come from
// initialize; its API answers on the hub's socket; a bound call goes to the fake GPT-Live upstream and its runs to the
// fake hub. The upstream drops right after the first session started, and the call reconnects by itself (link
// reconnecting, then live: #16264's "existing clients reconnect"). The app's own socket drops too, and the app dials
// again with resume: the run it had is followed to its answer, which the hub's agent.changed, sent over the process
// protocol, brings at once (the 5 s look is off). The program calls no route its scoped token is refused.
func TestCallReconnectsAgainstStandIn(t *testing.T) {
	setVar(t, &lookEvery, time.Hour) // only the hub's events wake the runs
	hub := agentHub(t)
	hub.manual = true
	var sessions atomic.Int32
	var mu sync.Mutex
	delegations := 0
	up := newFakeUpstream(t, func(u *fakeUpstream, c *websocket.Conn, f map[string]any) {
		switch f["type"] {
		case "session.start":
			u.send(c, map[string]any{"type": "session.started", "session": map[string]any{}})
			if sessions.Add(1) == 1 {
				_ = c.Close(websocket.StatusGoingAway, "upstream restarts")
			}
		case "session.commentary.append":
			if f["delegation_id"] != nil || f["event_id"] != nil {
				return
			}
			mu.Lock()
			delegations++
			id := delegations
			mu.Unlock()
			delegate(u, c, fmt.Sprintf("dlg%d", id), content(f))
		}
	})
	host, prog, api := startProgram(t, fmt.Sprintf(`{"url":%q,"dialect":"live","models":["m1"]}`, up.url()), hub.server(t).URL, "en")

	// The API answers as the built-in's: info, the form's models.
	res, err := http.Get(api + "/info")
	if err != nil {
		t.Fatal(err)
	}
	var info map[string]any
	_ = json.NewDecoder(res.Body).Decode(&info)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || info["protocol"] != float64(2) || info["setup"] != nil {
		t.Fatalf("info %d %v", res.StatusCode, info)
	}

	a := dialAt(t, api, boundStart("a1", nil))
	ready := a.until(ofType("ready"))
	if ready["model"] != "custom/m1" {
		t.Fatalf("ready %v", ready)
	}
	a.until(func(f map[string]any) bool { return f["type"] == "link" && f["state"] == "reconnecting" })
	a.until(func(f map[string]any) bool { return f["type"] == "link" && f["state"] == "live" })
	if n := sessions.Load(); n < 2 {
		t.Fatalf("%d upstream sessions", n)
	}
	if got := up.next("session.start")["session"].(map[string]any)["instructions"].(string); !strings.Contains(got, "Claude Code") {
		t.Fatalf("instructions: %s", got)
	}

	a.send(map[string]any{"type": "text", "text": "run the whole test suite"})
	m := hub.waitSent(1)
	if !isVoiceID(m.ID) || m.Session != "a1" {
		t.Fatalf("sent %+v", m)
	}
	a.runStates(m.ID, runSent)
	_ = a.c.CloseNow() // the phone loses its connection

	// The app dials again and resumes the run it had.
	a = dialAt(t, api, boundStart("a1", map[string]any{"resume": map[string]any{"runs": []map[string]any{
		{"id": m.ID, "msg_ids": []string{m.ID}, "task": "run the whole test suite", "base_seq": 0,
			"started_at": stamp(time.Now().Add(-time.Second)), "state": runSent},
	}}}))
	a.until(ofType("ready"))
	waitFor(t, "the resumed run to follow its conversation", func() bool { return prog.pl.link.watched(linkKey{"m", "a1"}) })
	if prog.pl.link.language() != "en" {
		t.Fatalf("language %q, initialize said en", prog.pl.link.language())
	}

	// The turn ends: the hub tells the program over the protocol, as the manager hands an extension its events (the
	// fake hub has no link of this program's: only this event can wake the run).
	hub.status("a1", "working")
	hub.add("a1", proto.Item{Role: "assistant", Kind: proto.KindText, Text: "All 212 tests passed."})
	hub.end("a1")
	ended := time.Now()
	if err := host.Hear("agent.changed", map[string]any{"machine_id": "m", "session_id": "a1", "ended": true}); err != nil {
		t.Fatal(err)
	}
	if got := content(up.nextMatch("the answer, said", func(f map[string]any) bool {
		return said(f) || f["type"] == "session.commentary.append" && strings.Contains(content(f), "All 212 tests passed")
	})); !strings.Contains(got, "All 212 tests passed") {
		t.Fatalf("said: %s", got)
	}
	if took := time.Since(ended); took > 2*time.Second {
		t.Fatalf("answered %v after the turn ended", took)
	}
	a.runStates(m.ID, runDone)
	if got := hub.otherRoutes(); len(got) != 0 {
		t.Fatalf("asked the hub %v", got)
	}
}

// Before initialize the API answers 503 (starting), not a plugin without its settings; initialize with settings that
// do not read fails, so the hub shows the extension's error.
func TestProgramBeforeAndAtInitialize(t *testing.T) {
	setVar(t, &readyWait, 50*time.Millisecond)
	prog := Program("1.0.0", json.RawMessage(programManifest), log.New(io.Discard, "", 0))
	api := httptest.NewServer(prog.HTTP)
	defer api.Close()
	res, err := http.Get(api.URL + "/info")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("before initialize: %d", res.StatusCode)
	}
	if _, err := prog.Init(t.Context(), &ext.Init{InitializeParams: extwire.InitializeParams{Config: json.RawMessage(`[1]`)}}, nil); err == nil {
		t.Fatal("settings that do not read were taken")
	}
}
