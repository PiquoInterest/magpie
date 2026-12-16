package provider

import (
	"net/http"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// An agent with a hundred calls out had every answer and three steps of
// every usage reading take loginsMu, a lock on a file, to find nothing to
// change: the calls queued on that one file past the 30s a request may
// wait to be routed, and 504'd. With the lock held elsewhere, what
// changes nothing returns at once, a change is still written, and an
// older reading still doesn't undo a newer verdict.
func TestPluginSignInNoteTakesNoFileLockForNothing(t *testing.T) {
	claudeHome(t)
	pp := plugin.Provider{ID: "fakeco"}
	agent := pluginAgent(pp)
	saveLogins(t, savedLogin{Agent: agent, User: "a@fake", Home: "k1", On: true, Plan: "pro"})
	text := func(user string) string { return user + " lapsed" }
	row := func() savedLogin {
		for _, l := range readLogins() {
			if l.Agent == agent && l.Home == "k1" {
				return l
			}
		}
		t.Fatal("the row is gone")
		return savedLogin{}
	}

	loginsMu.Lock()
	done := make(chan uint64, 1)
	go func() {
		keepPluginPlan(pp, "k1", "pro")
		notePluginLapseOf(agent, "k1", http.StatusOK, toldNow, text)
		keepPluginPlan(pp, "unknown", "max")
		done <- pluginSignInAt()
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		loginsMu.Unlock()
		<-done
		t.Fatal("what changes nothing waited for the logins file's lock")
	}
	loginsMu.Unlock()

	keepPluginPlan(pp, "k1", "max")
	if got := row().Plan; got != "max" {
		t.Fatalf("a new plan wasn't written: %q", got)
	}
	began := pluginSignInAt()
	notePluginLapseOf(agent, "k1", http.StatusUnauthorized, toldNow, text)
	if got := row().Lapsed; got != "a@fake lapsed" {
		t.Fatalf("a refusal wasn't marked: %q", got)
	}
	// a reading begun before the refusal doesn't clear it
	notePluginLapseOf(agent, "k1", http.StatusOK, began, text)
	if got := row().Lapsed; got == "" {
		t.Fatal("an older reading cleared a newer refusal")
	}
	notePluginLapseOf(agent, "k1", http.StatusOK, toldNow, text)
	if got := row().Lapsed; got != "" {
		t.Fatalf("a newer answer didn't clear it: %q", got)
	}
}
