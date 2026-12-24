package munit

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/yankeguo/minit/pkg/shellquote"
)

const (
	EnvPrefixUnit = "MINIT_UNIT_"
)

// DetectEnvInfixes detects infixes from environment variables
func DetectEnvInfixes(env map[string]string) (infixes []string) {
	_infixes := map[string]struct{}{}

	for key := range env {
		if !strings.HasPrefix(key, EnvPrefixUnit) {
			continue
		}
		key = strings.TrimPrefix(key, EnvPrefixUnit)
		if strings.HasSuffix(key, "_COMMAND") {
			// anything with _COMMAND is a unit
			key = strings.TrimSuffix(key, "_COMMAND")
			if key == "" {
				continue
			}
			_infixes[key] = struct{}{}
		} else if strings.HasSuffix(key, "_FILES") {
			// anything with _FILES and has _KIND set to render is a render unit
			key = strings.TrimSuffix(key, "_FILES")
			if key == "" {
				continue
			}
			if env[EnvPrefixUnit+key+"_KIND"] == KindRender {
				_infixes[key] = struct{}{}
			}
		}
	}

	for infix := range _infixes {
		infixes = append(infixes, infix)
	}
	sort.Strings(infixes)

	return
}

// LoadEnvWithInfix loads one MINIT_UNIT_<infix>_* definition.
func LoadEnvWithInfix(env map[string]string, infix string) (Unit, bool, error) {
	prefix := EnvPrefixUnit + infix + "_"
	get := func(field string) string { return env[prefix+field] }
	u := Unit{Kind: get("KIND"), Name: get("NAME"), Group: get("GROUP")}
	if u.Kind == "" {
		u.Kind = KindDaemon
	}
	if _, known := knownUnitKind[u.Kind]; !known {
		return Unit{}, false, fmt.Errorf("unsupported $%sKIND: %s", prefix, u.Kind)
	}
	if u.Name == "" {
		u.Name = "env-" + strings.ToLower(infix)
	}

	if v, ok := env[prefix+"COUNT"]; ok {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || n < 1 || n > maxReplicas {
			return Unit{}, false, fmt.Errorf("%sCOUNT must be between 1 and %d", prefix, maxReplicas)
		}
		u.Count = n
	}
	if v, ok := env[prefix+"ORDER"]; ok {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return Unit{}, false, fmt.Errorf("%sORDER: %w", prefix, err)
		}
		u.Order = n
	}
	var blocking bool
	for _, field := range []struct {
		name string
		dst  *bool
	}{
		{"CRITICAL", &u.Critical}, {"IMMEDIATE", &u.Immediate}, {"RAW", &u.Raw}, {"BLOCKING", &blocking},
	} {
		if v, ok := env[prefix+field.name]; ok {
			b, err := strconv.ParseBool(strings.TrimSpace(v))
			if err != nil {
				return Unit{}, false, fmt.Errorf("%s%s: %w", prefix, field.name, err)
			}
			*field.dst = b
		}
	}
	if _, ok := env[prefix+"BLOCKING"]; ok && u.Kind == KindOnce {
		u.Blocking = &blocking
	}

	if u.Kind == KindRender {
		for _, item := range strings.Split(get("FILES"), ";") {
			if item = strings.TrimSpace(item); item != "" {
				u.Files = append(u.Files, item)
			}
		}
		if len(u.Files) == 0 {
			return Unit{}, false, fmt.Errorf("missing environment variable $%sFILES", prefix)
		}
	} else {
		u.Dir, u.Shell, u.Charset = get("DIR"), get("SHELL"), get("CHARSET")
		cmd := get("COMMAND")
		if u.Shell != "" {
			// Preserve the exact script, including quotes, whitespace and newlines.
			if strings.TrimSpace(cmd) != "" {
				u.Command = []string{cmd}
			}
		} else {
			argv, err := shellquote.Split(cmd)
			if err != nil {
				return Unit{}, false, fmt.Errorf("%sCOMMAND: %w", prefix, err)
			}
			u.Command = argv
		}
		if len(u.Command) == 0 {
			return Unit{}, false, fmt.Errorf("missing environment variable $%sCOMMAND", prefix)
		}
		for _, item := range strings.Split(get("ENV"), ";") {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			k, v, ok := strings.Cut(item, "=")
			if !ok || k == "" {
				return Unit{}, false, fmt.Errorf("%sENV: expected KEY=value", prefix)
			}
			if u.Env == nil {
				u.Env = make(map[string]string)
			}
			u.Env[k] = v
		}
	}
	if u.Kind == KindCron {
		u.Cron = get("CRON")
		if u.Cron == "" {
			return Unit{}, false, fmt.Errorf("missing environment variable $%sCRON", prefix)
		}
	}
	if v, ok := env[prefix+"SUCCESS_CODES"]; ok {
		for _, item := range strings.Split(v, ",") {
			code, err := strconv.Atoi(strings.TrimSpace(item))
			if err != nil || code < -1 || code > 255 {
				return Unit{}, false, fmt.Errorf("%sSUCCESS_CODES: expected comma-separated exit codes (-1..255)", prefix)
			}
			u.SuccessCodes = append(u.SuccessCodes, code)
		}
	}
	return u, true, nil
}
