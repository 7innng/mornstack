package planner

import (
	"slices"
	"testing"
)

func TestDirectProxyFollowsEnabledLocalSystemEndpoint(t *testing.T) {
	for _, tc := range []struct{ output, want string }{
		{"HTTPSEnable : 1\nHTTPSProxy : 127.0.0.1\nHTTPSPort : 7897", "http://127.0.0.1:7897"},
		{"HTTPSEnable : 0\nHTTPSProxy : 127.0.0.1\nHTTPSPort : 7897", ""},
		{"HTTPSEnable : 1\nHTTPSProxy : 192.168.1.18\nHTTPSPort : 7897", ""},
		{"SOCKSEnable : 1\nSOCKSProxy : ::1\nSOCKSPort : 1080", "socks5h://[::1]:1080"},
	} {
		if got := systemProxy(tc.output); got != tc.want {
			t.Fatalf("proxy = %q, want %q", got, tc.want)
		}
	}
	endpoint := "http://127.0.0.1:7897"
	if env := commandEnv("/home", "/home/codex", route{proxy: endpoint}); !slices.Contains(env, "HTTPS_PROXY="+endpoint) {
		t.Fatalf("direct command is missing its configured system proxy")
	}
	if env := commandEnv("/home", "/home/codex", route{id: "magpie", proxy: endpoint}); slices.Contains(env, "HTTPS_PROXY="+endpoint) {
		t.Fatal("direct proxy leaked into a local gateway connection")
	}
	for _, tc := range []struct{ raw, want string }{
		{"127.0.0.1:7897", "http://127.0.0.1:7897"},
		{"http=127.0.0.1:7890;https=127.0.0.1:7897", "http://127.0.0.1:7897"},
		{"socks=127.0.0.1:1080", "socks5h://127.0.0.1:1080"},
		{"192.168.1.20:7897", ""},
	} {
		if got := parseWindowsProxyServer(tc.raw); got != tc.want {
			t.Fatalf("parseWindowsProxyServer(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}
