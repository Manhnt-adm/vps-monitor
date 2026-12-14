package collector

import (
	"regexp"
	"strings"
)

const (
	redactMask        = "***"
	maxCmdlineRunes   = 160
	cmdlineTruncSuff  = "..."
)

var (
	urlCredsRe  = regexp.MustCompile(`://[^:\s/@]*:[^\s/@]+@`)
	bearerRe    = regexp.MustCompile(`(?i)\b(Bearer)\s+([^\s"']+)`)
	inlineEnvRe = regexp.MustCompile(`(?i)\b([A-Z0-9_]*(?:TOKEN|SECRET|PASSWORD|PASSWD|API_KEY|APIKEY|AUTH|PRIVATE_KEY)[A-Z0-9_]*)=([^\s"']+)`)
)

var sensitiveLongFlags = map[string]bool{
	"--token":    true,
	"--password": true,
	"--passwd":   true,
	"--pass":     true,
	"--secret":   true,
	"--api-key":  true,
	"--apikey":   true,
	"--auth":     true,
	"--key":      true,
}

var sensitiveShortFlags = map[string]bool{
	"-p": true,
	"-k": true,
}

func isSensitiveFlag(flag string) bool {
	if sensitiveShortFlags[flag] {
		return true
	}
	return sensitiveLongFlags[strings.ToLower(flag)]
}

// RedactCmdline sanitizes a process command line by normalizing NUL bytes and
// whitespace, masking sensitive flags, Bearer tokens, URL credentials, and
// inline secret environment assignments, and truncating to 160 runes.
func RedactCmdline(raw string) string {
	cleaned := strings.ReplaceAll(raw, "\x00", " ")
	fields := strings.Fields(cleaned)
	if len(fields) == 0 {
		return ""
	}

	s := strings.Join(fields, " ")
	s = urlCredsRe.ReplaceAllString(s, "://***:***@")
	s = bearerRe.ReplaceAllString(s, "$1 "+redactMask)
	s = inlineEnvRe.ReplaceAllString(s, "$1="+redactMask)

	tokens := strings.Fields(s)
	out := make([]string, 0, len(tokens))
	maskNext := false

	for _, tok := range tokens {
		if maskNext {
			out = append(out, redactMask)
			maskNext = false
			continue
		}

		if eqIdx := strings.IndexByte(tok, '='); eqIdx > 0 {
			flag := tok[:eqIdx]
			if isSensitiveFlag(flag) {
				out = append(out, flag+"="+redactMask)
				continue
			}
		}

		if isSensitiveFlag(tok) {
			out = append(out, tok)
			maskNext = true
			continue
		}

		out = append(out, tok)
	}

	res := strings.Join(out, " ")
	runes := []rune(res)
	if len(runes) > maxCmdlineRunes {
		return string(runes[:maxCmdlineRunes-len(cmdlineTruncSuff)]) + cmdlineTruncSuff
	}
	return res
}
