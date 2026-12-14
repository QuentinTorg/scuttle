package main

import "net/url"

// Match Docker CLI selection precedence for the label only. Docker remains the
// authority for connections, SSH/TLS authentication, and context resolution.
func dockerTargetLabel(contextName, host, contextOverride string) string {
	if contextOverride != "" {
		return "context: " + contextOverride
	}
	if host != "" {
		u, err := url.Parse(host)
		if err != nil || u.Scheme == "" || u.Opaque != "" {
			return "DOCKER_HOST override"
		}
		// A target label is not an authentication log. Do not expose URL credentials,
		// query strings, or fragments if an unusual host value includes them.
		u.User = nil
		u.RawQuery = ""
		u.ForceQuery = false
		u.Fragment = ""
		u.RawFragment = ""
		return "host: " + u.String()
	}
	return "context: " + contextName
}
