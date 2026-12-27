// Package runtimeenv validates plain variables at the storage and executor
// boundaries. Do not add server dependencies to this executor package.
package runtimeenv

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxBytes = 4096

var key = regexp.MustCompile(`^[A-Za-z_][A-Za-z_0-9]{0,127}$`)

// The build agent sets its own environment. Do not allow a project to replace
// the search path, interpreter startup hooks, loader options or credential
// sources by changing a variable. Only ordinary application values belong here.
var reserved = regexp.MustCompile(`^(MATRESTRA_|LD_|DYLD_|BASH|ZSH|GIT_|PYTHON|RUBY|PERL|FFI_|LUA|GCONV_|MALLOC_|NPM_CONFIG_|NODE_|SSH_|SSL_|CURL_|JAVA_TOOL_OPTIONS$|JDK_JAVA_OPTIONS$|_JAVA_OPTIONS$|GODEBUG$|GOFLAGS$|GOTOOLCHAIN$|GOENV$|GOWORK$|GOPATH$|GOROOT$|LC_|DOTNET_|COMPOSER_|BUNDLE_|GEM_|PIP_|PHP_|RUSTC|CARGO_|MAKEFLAGS$|MAKEFILES$|SHELLOPTS$|ENV$|IFS$|CDPATH$|PATH$|HOME$|SHELL$|LANG$|LANGUAGE$|LOCPATH$|NLSPATH$|PS[0-4]$|PROMPT_COMMAND$|PWD$|OLDPWD$|TMPDIR$|TMP$|TEMP$|USER$|LOGNAME$|HOSTNAME$|SHLVL$|_$)`)
var sensitive = regexp.MustCompile(`(?i)(password|passphrase|passwd|(^|_)pwd($|_)|secret|credential|token|bearer|authorization|cookie|private[ _-]?key|access[ _-]?key|api[ _-]?key|signature|session[ _-]?id|密钥|口令|密码|://[^ /]+@|[?&][^= ]+=|-----BEGIN |gh[pousr]_|github_pat_|glpat-)`)

var opaque = regexp.MustCompile(`[a-zA-Z0-9+/=_-]{40,}`)

func ValidName(name string) bool {
	upper := strings.ToUpper(name)
	return key.MatchString(name) && (upper == "NODE_ENV" || !reserved.MatchString(upper)) && !sensitive.MatchString(name)
}

func Valid(name, value string) bool {
	return ValidName(name) && ValidValue(value)
}

func ValidValue(value string) bool {
	return len(value) <= MaxBytes && utf8.ValidString(value) &&
		!strings.Contains(value, "${") && !strings.Contains(value, "{{") &&
		!sensitive.MatchString(value) && !opaque.MatchString(value) && value != "••••••••••••" &&
		strings.IndexFunc(value, func(r rune) bool {
			return r != '\t' && r != '\r' && r != '\n' && (unicode.IsControl(r) || unicode.In(r, unicode.Cf))
		}) < 0
}
