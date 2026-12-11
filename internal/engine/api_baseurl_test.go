package engine

import (
	"strings"
	"testing"
)

func TestCheckBaseURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://virtdock.example.com":    "",
		"http://192.0.2.10:8080/virtdock": "",
		"https:/virtdock.example.com":     "missing a slash: it should start with https://, e.g. https://virtdock.example.com",
		"virtdock.example.com":            "no http:// or https:// in front, e.g. https://virtdock.example.com",
		"ftp://virtdock.example.com":      "must start with http:// or https://, not ftp://",
		"https://":                        "no host name",
	} {
		err := checkBaseURL(in)
		switch {
		case want == "" && err != nil:
			t.Errorf("%s: %v", in, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("%s: got %v, want …%s…", in, err, want)
		}
	}
}
