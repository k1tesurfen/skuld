package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestPlistHasPathForHerdr(t *testing.T) {
	var buf bytes.Buffer
	err := plistTemplate.Execute(&buf, map[string]string{"Label": agentLabel, "Program": "/x/skuld", "Log": "/x/log", "Path": agentPATH})
	if err != nil {
		t.Fatal(err)
	}
	s := buf.String()
	for _, want := range []string{"<string>skuld.daemon</string>", "<string>/x/skuld</string>", "<string>daemon</string>", "/opt/homebrew/bin", "<key>KeepAlive</key>"} {
		if !strings.Contains(s, want) {
			t.Errorf("plist lacks %q", want)
		}
	}
}
