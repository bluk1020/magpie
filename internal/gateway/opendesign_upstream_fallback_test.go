package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Open Design Cloud's amr-link answers a request it, or the vendor behind
// it, turns away with a 400 "[code=upstream_error]" (opendesign_tools.go).
// That is the relay's own word that the provider behind it failed, not a
// word about the request's shape: another member of the group may answer,
// as for a relay's "Upstream request failed" (#4632). Every turn that met
// it died on that seat, the group's next member never asked.
const openDesignUpstream400 = `{"message":"[code=upstream_error] The request could not be completed.","type":"upstream_error"}`

// sub2apiUpstream400 is the wording upstreamFailedWords already reads.
const sub2apiUpstream400 = `{"error":{"type":"upstream_error","message":"Upstream request failed"}}`

func TestShapeRefusedOpenDesignUpstream(t *testing.T) {
	fresh(t)
	for _, x := range []struct {
		status int
		body   string
		want   bool
	}{
		{400, openDesignUpstream400, true},
		{422, openDesignUpstream400, true},
		{400, sub2apiUpstream400, true},
		{400, `{"error":{"message":"messages: field required"}}`, false},
		{400, `{"error":{"message":"This model's maximum context length is 128000 tokens"}}`, false},
		{500, openDesignUpstream400, false},
	} {
		if got := shapeRefused(x.status, []byte(x.body)); got != x.want {
			t.Errorf("shapeRefused(%d, %s) = %v, want %v", x.status, x.body, got, x.want)
		}
	}
}

func TestRetryableOpenDesignUpstream(t *testing.T) {
	fresh(t)
	for _, x := range []struct {
		status int
		body   string
		want   bool
	}{
		{400, openDesignUpstream400, true},
		{422, openDesignUpstream400, true},
		{400, sub2apiUpstream400, true},
		{400, `{"error":{"message":"messages: field required"}}`, false},
	} {
		if got := retryable(x.status, []byte(x.body)); got != x.want {
			t.Errorf("retryable(%d, %s) = %v, want %v", x.status, x.body, got, x.want)
		}
	}
}

// A group whose first seat is Open Design answering 400 upstream_error
// asks its next member, twice over, and doesn't rest the first: the same
// seat is asked first again on the next turn.
func TestGroupFailsOverOpenDesignUpstream(t *testing.T) {
	fresh(t)
	a := &scripted{replies: []reply{{400, "", openDesignUpstream400}}}
	b := &scripted{replies: []reply{{200, "", chatOK}}}
	scriptedOn(t, "a", provider.Chat, a)
	scriptedOn(t, "b", provider.Chat, b)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	for i := 1; i <= 2; i++ {
		code, body := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
		if code != 200 || !strings.Contains(body, "hello") || a.n != i || b.n != i {
			t.Fatalf("request %d: %d %s (a %d, b %d)", i, code, body, a.n, b.n)
		}
	}
	r := s.trace.routes[len(s.trace.routes)-1]
	if len(r.Tries) != 2 || r.Tries[0].Status != 400 || r.Tries[0].Fail != failShape || r.Tries[0].Rest != nil {
		t.Fatalf("tries %+v", r.Tries)
	}
}
