package domain

import (
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
)

// Addresses are browser shortcuts. They never grant permission to probe a
// network, run a command or bypass the monitor's independent destination rules.
func NormalizeService(v *api.ProjectService) bool {
	v.Name = strings.TrimSpace(v.Name)
	if !ValidService(v.Service, v.Name) || v.Revision < 0 || v.Remove && v.Revision == 0 {
		return false
	}
	switch v.ServiceType {
	case "":
		v.ServiceType = "API"
	case "WEB", "API", "WORKER", "SCHEDULED_JOB", "STATIC_SITE", "DOCKER_SERVICE", "CUSTOM":
	default:
		return false
	}
	v.Description = strings.TrimSpace(v.Description)
	if utf8.RuneCountInString(v.Description) > 500 || strings.ContainsRune(v.Description, 0) ||
		secret.MatchString(v.Description) || len(v.Addresses) > 100 || len(v.Products) > 100 {
		return false
	}
	tags := make(map[string]bool)
	for i, tag := range v.Tags {
		tag = strings.TrimSpace(tag)
		k := strings.ToLower(tag)
		if tag == "" || utf8.RuneCountInString(tag) > 40 || strings.IndexFunc(tag, unicode.IsControl) >= 0 || tags[k] || secret.MatchString(tag) {
			return false
		}
		tags[k] = true
		v.Tags[i] = tag
	}
	repos := make(map[string]bool)
	for i := range v.Repositories {
		r := &v.Repositories[i]
		r.Path = strings.TrimSpace(r.Path)
		if r.Path == "" {
			r.Path = "."
		}
		if !Alias(r.Alias) || repos[r.Alias] || r.Path != "." && (!Relative(r.Path) || secret.MatchString(r.Path)) {
			return false
		}
		repos[r.Alias] = true
	}
	products := make(map[string]bool)
	for _, name := range v.Products {
		if !Alias(name) || products[name] {
			return false
		}
		products[name] = true
	}
	seen := make(map[string]bool)
	for index := range v.Addresses {
		addr := &v.Addresses[index]
		addr.Name = strings.TrimSpace(addr.Name)
		addr.URL = strings.TrimSpace(addr.URL)
		if !ValidService(v.Service, addr.Name) || len(addr.URL) > 2048 ||
			strings.Contains(addr.URL, "\\") || strings.IndexFunc(addr.URL, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0 ||
			secret.MatchString(addr.URL) {
			return false
		}
		u, err := url.Parse(addr.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil ||
			u.Hostname() == "" || strings.HasSuffix(u.Host, ":") {
			return false
		}
		if port := u.Port(); port != "" {
			n, err := strconv.ParseUint(port, 10, 16)
			if err != nil || n == 0 {
				return false
			}
		}
		u.Host = strings.ToLower(u.Host)
		addr.URL = u.String()
		if seen[addr.URL] {
			return false
		}
		seen[addr.URL] = true
	}
	return true
}
