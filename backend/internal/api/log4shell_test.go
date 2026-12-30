package api

import (
	"strings"
	"testing"
)

func TestLog4jFix(t *testing.T) {
	for v, want := range map[string]string{
		"1.6.4": "", "1.7.10": "17-111", "1.11.2": "17-111", "1.12": "112-116", "1.16.5": "112-116",
		"1.17.1": "NoLookups", "1.18": "NoLookups", "1.18.1": "", "1.21.1": "", "26.1": "",
	} {
		arg, link := log4jFix(v)
		if (want == "") != (arg == "") || !strings.Contains(arg, want) {
			t.Errorf("%s: %q", v, arg)
		}
		if strings.Contains(arg, "configurationFile") != (link != "") {
			t.Errorf("%s: link %q", v, link)
		}
	}
	in := installReq{Type: "vanilla", MemoryGB: 2}
	if s := startScript(in, "1.12.2", "/j8"); !strings.Contains(s, "-Xmx2G -Dlog4j.configurationFile=log4j2_112-116.xml\"") {
		t.Error(s)
	}
	in.Type = "fabric"
	if s := startScript(in, "1.16.5", "/j8"); strings.Contains(s, "log4j") {
		t.Error(s)
	}
}
