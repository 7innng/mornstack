package planner

import (
	"context"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/7innng/mornstack/internal/model"
)

// DetectLocalProxy only follows explicit loopback proxies. The Magpie connection
// and capability fixtures keep using their own local addresses.
func DetectLocalProxy(ctx context.Context) string {
	for _, name := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		if endpoint := loopbackProxyURL(os.Getenv(name)); endpoint != "" {
			return endpoint
		}
	}
	return detectOSLocalProxy(ctx)
}

// parseWindowsProxyServer handles both "127.0.0.1:7897" and
// "http=127.0.0.1:7897;https=127.0.0.1:7897;socks=127.0.0.1:7898" registry values.
func parseWindowsProxyServer(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "=") {
		if strings.Contains(raw, "://") {
			return loopbackProxyURL(raw)
		}
		return loopbackProxyURL("http://" + raw)
	}
	byScheme := make(map[string]string)
	for _, entry := range strings.Split(raw, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(entry), "=")
		if !ok {
			continue
		}
		byScheme[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
	}
	for _, key := range []string{"https", "http"} {
		if val := byScheme[key]; val != "" {
			candidate := val
			if !strings.Contains(candidate, "://") {
				candidate = "http://" + candidate
			}
			if ep := loopbackProxyURL(candidate); ep != "" {
				return ep
			}
		}
	}
	if val := byScheme["socks"]; val != "" {
		candidate := val
		if !strings.Contains(candidate, "://") {
			candidate = "socks5h://" + candidate
		}
		return loopbackProxyURL(candidate)
	}
	return ""
}

func loopbackProxyURL(raw string) string {
	endpoint, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || endpoint.Host == "" || endpoint.User != nil || endpoint.RawQuery != "" ||
		endpoint.Fragment != "" || (endpoint.Path != "" && endpoint.Path != "/") {
		return ""
	}
	host := endpoint.Hostname()
	ip := net.ParseIP(host)
	if !strings.EqualFold(host, "localhost") && (ip == nil || !ip.IsLoopback()) {
		return ""
	}
	port, err := strconv.Atoi(endpoint.Port())
	if err != nil || port < 1 || port > 65535 {
		return ""
	}
	switch endpoint.Scheme {
	case "http", "https", "socks5", "socks5h":
		return endpoint.String()
	default:
		return ""
	}
}

func systemProxy(raw string) string {
	values := make(map[string]string)
	for _, line := range strings.Split(raw, "\n") {
		key, value, ok := strings.Cut(line, " : ")
		if ok {
			values[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	for _, kind := range []string{"HTTPS", "HTTP"} {
		if values[kind+"Enable"] != "1" {
			continue
		}
		if endpoint := loopbackProxyURL("http://" + net.JoinHostPort(values[kind+"Proxy"], values[kind+"Port"])); endpoint != "" {
			return endpoint
		}
	}
	if values["SOCKSEnable"] == "1" {
		return loopbackProxyURL("socks5h://" + net.JoinHostPort(values["SOCKSProxy"], values["SOCKSPort"]))
	}
	return ""
}

func selectedProxy(ctx context.Context, settings model.Settings) string {
	switch settings.ProxyMode {
	case "off":
		return ""
	case "manual":
		return settings.ProxyURL
	default:
		return DetectLocalProxy(ctx)
	}
}
