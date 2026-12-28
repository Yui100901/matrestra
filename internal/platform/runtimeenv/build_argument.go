package runtimeenv

import "strings"

// Docker's predefined proxy, platform and builder variables affect the
// builder itself. Only user-declared application parameters are supported.
func BuildName(s string) bool {
	if !ValidName(s) {
		return false
	}
	v := strings.ToUpper(s)
	for _, prefix := range []string{"BUILDKIT_", "DOCKER_", "BUILDX_"} {
		if strings.HasPrefix(v, prefix) {
			return false
		}
	}
	switch v {
	case "HTTP_PROXY", "HTTPS_PROXY", "FTP_PROXY", "ALL_PROXY", "NO_PROXY", "TARGETPLATFORM", "TARGETOS", "TARGETARCH", "TARGETVARIANT", "BUILDPLATFORM", "BUILDOS", "BUILDARCH", "BUILDVARIANT":
		return false
	}
	return true
}
