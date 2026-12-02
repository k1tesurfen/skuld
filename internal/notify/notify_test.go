package notify

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type call struct {
	name string
	args []string
}

func fakeRunner(calls *[]call, herdrOut string, herdrErr error) Runner {
	return func(_ context.Context, name string, args ...string) ([]byte, error) {
		*calls = append(*calls, call{name, args})
		if strings.HasSuffix(name, "herdr") {
			return []byte(herdrOut), herdrErr
		}
		return nil, nil
	}
}

const shown = `{"id":"cli:notification:show","result":{"reason":"shown","shown":true,"type":"notification_show"}}`
const limited = `{"id":"cli:notification:show","result":{"reason":"rate_limited","shown":false,"type":"notification_show"}}`

func TestAutoUsesHerdrAndPlaysOwnSound(t *testing.T) {
	var calls []call
	var played string
	n := &Notifier{Channel: "auto", Sound: "/s.aiff", Herdr: "/bin/herdr", Run: fakeRunner(&calls, shown, nil), Play: func(p string) { played = p }}
	via, err := n.Send(context.Background(), "New task · Logo", "Relaunch · from Alex")
	if err != nil || via != "herdr" {
		t.Fatalf("%q %v", via, err)
	}
	want := []string{"notification", "show", "New task · Logo", "--body", "Relaunch · from Alex", "--sound", "none"}
	if len(calls) != 1 || strings.Join(calls[0].args, "|") != strings.Join(want, "|") {
		t.Errorf("calls %+v", calls)
	}
	if played != "/s.aiff" {
		t.Error("sound not played")
	}
}

func TestAutoFallsBackToMacOS(t *testing.T) {
	for name, tc := range map[string]struct {
		out string
		err error
	}{"not shown": {limited, nil}, "herdr fails": {"", errors.New("no server")}, "garbage": {"hello", nil}} {
		var calls []call
		n := &Notifier{Channel: "auto", Herdr: "/bin/herdr", Run: fakeRunner(&calls, tc.out, tc.err), Play: func(string) {}}
		via, err := n.Send(context.Background(), `Say "hi"`, "body")
		if err != nil || via != "macos" || len(calls) != 2 || calls[1].name != "/usr/bin/osascript" {
			t.Errorf("%s: via %q err %v calls %+v", name, via, err, calls)
			continue
		}
		if args := calls[1].args; args[len(args)-2] != `Say "hi"` || args[len(args)-1] != "body" {
			t.Errorf("%s: title/body must be passed as arguments: %q", name, args)
		}
	}
}

func TestExplicitChannels(t *testing.T) {
	var calls []call
	n := &Notifier{Channel: "herdr", Herdr: "/bin/herdr", Run: fakeRunner(&calls, limited, nil), Play: func(string) {}}
	if _, err := n.Send(context.Background(), "t", "b"); err == nil || len(calls) != 1 {
		t.Errorf("herdr-only must not fall back: %v %+v", err, calls)
	}
	calls = nil
	n.Channel = "macos"
	if via, _ := n.Send(context.Background(), "t", "b"); via != "macos" || len(calls) != 1 {
		t.Errorf("macos: %q %+v", via, calls)
	}
	calls = nil
	n.Channel = "off"
	if via, err := n.Send(context.Background(), "t", "b"); via != "" || err != nil || len(calls) != 0 {
		t.Errorf("off: %q %v %+v", via, err, calls)
	}
}
