package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Mpaape/AurumCode/internal/security/redaction"
)

func TestPluginVerbAndHelp(t *testing.T) {
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{nil, 2, "missing verb (list, ingest, destino or issues)"},
		{[]string{"--json"}, 2, "missing verb"},
		{[]string{"--unknown"}, 2, "flag provided but not defined"},
		{[]string{"bogus"}, 2, "unknown verb"},
		{[]string{"-h"}, 0, "usage: aurumcode plugin"},
		{[]string{"--help"}, 0, "-plugin-exit"},
		{[]string{"ingest", "--help"}, 0, "-sarif"},
	} {
		var out, errOut bytes.Buffer
		code := runPlugin(tc.args, &out, &errOut, redaction.NewFilter())
		message, other := &errOut, &out
		if tc.code == 0 {
			message, other = &out, &errOut
		}
		if code != tc.code || !strings.Contains(message.String(), tc.want) || other.Len() != 0 {
			t.Errorf("plugin %q: exit %d, stdout %q, stderr %q", tc.args, code, out.String(), errOut.String())
		}
	}
}
