// Package repro implements parsing and validation helpers for the
// reproducible-builds.org specifications:
//   - SOURCE_DATE_EPOCH: https://reproducible-builds.org/specs/source-date-epoch/
//   - BUILD_PATH_PREFIX_MAP: https://reproducible-builds.org/specs/build-path-prefix-map/
package repro

import (
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
)

// MaxCompilerEpoch is the maximum timestamp accepted by GCC, Clang and Zig's
// Aro preprocessor (9999-12-31T23:59:59Z). The SOURCE_DATE_EPOCH spec requires
// [1 .. 3000000000], recommends [0 .. 9999999999], and allows [0 .. 2^63-1].
const MaxCompilerEpoch = 253402300799

// ErrInvalidEpoch reports a malformed SOURCE_DATE_EPOCH value.
var ErrInvalidEpoch = errors.New("invalid SOURCE_DATE_EPOCH")

// ErrInvalidPrefixMap reports a malformed BUILD_PATH_PREFIX_MAP value.
var ErrInvalidPrefixMap = errors.New("invalid BUILD_PATH_PREFIX_MAP")

// ParseSourceDateEpoch validates an ASCII decimal integer in [0, math.MaxInt64]
// with no sign, whitespace, or fractional component, matching the
// SOURCE_DATE_EPOCH specification.
func ParseSourceDateEpoch(raw string) (int64, error) {
	if raw == "" {
		return 0, fmt.Errorf("%w: empty value", ErrInvalidEpoch)
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, fmt.Errorf("%w: %q must contain only ASCII digits", ErrInvalidEpoch, raw)
		}
	}
	val, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || val < 0 || val > math.MaxInt64 {
		return 0, fmt.Errorf("%w: %q out of range", ErrInvalidEpoch, raw)
	}
	return val, nil
}

// ValidateSourceDateEpoch validates a SOURCE_DATE_EPOCH string when non-empty.
// Callers that distinguish unset from set-to-empty should use LookupSourceDateEpoch.
func ValidateSourceDateEpoch(raw string) error {
	if raw == "" {
		return nil
	}
	_, err := ParseSourceDateEpoch(raw)
	return err
}

// CanonicalSourceDateEpoch validates raw and returns its canonical base-10
// representation (preserving "0" for zero and rejecting malformed values).
// Because compilers may treat leading zeroes as decimal strings, callers that
// key caches on the value should store the canonical form when they want
// equivalent timestamps to share cache entries.
func CanonicalSourceDateEpoch(raw string) (string, error) {
	val, err := ParseSourceDateEpoch(raw)
	if err != nil {
		return "", err
	}
	return strconv.FormatInt(val, 10), nil
}

// LookupSourceDateEpoch reads SOURCE_DATE_EPOCH from the current environment.
// If unset, it returns ("", false, nil). If set (including to ""), it validates
// the value per specification and returns its exact raw string alongside ok=true.
func LookupSourceDateEpoch() (string, bool, error) {
	raw, ok := os.LookupEnv("SOURCE_DATE_EPOCH")
	if !ok {
		return "", false, nil
	}
	if _, err := ParseSourceDateEpoch(raw); err != nil {
		return "", true, err
	}
	return raw, true, nil
}

// PrefixMapping is a single entry in BUILD_PATH_PREFIX_MAP mapping a
// build-time Source prefix to a reproducible Target prefix.
type PrefixMapping struct {
	Target string
	Source string
}

// DecodePrefixElement decodes a single BUILD_PATH_PREFIX_MAP key or value.
// Only %# (%), %+ (=), and %. (:) are valid escape sequences.
func DecodePrefixElement(s string) (string, error) {
	if !strings.ContainsRune(s, '%') {
		return s, nil
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			b.WriteByte(s[i])
			continue
		}
		i++
		if i >= len(s) {
			return "", fmt.Errorf("%w: trailing '%%' in %q", ErrInvalidPrefixMap, s)
		}
		switch s[i] {
		case '#':
			b.WriteByte('%')
		case '+':
			b.WriteByte('=')
		case '.':
			b.WriteByte(':')
		default:
			return "", fmt.Errorf("%w: invalid escape '%%%c' in %q", ErrInvalidPrefixMap, s[i], s)
		}
	}
	return b.String(), nil
}

// EncodePrefixElement escapes %, =, and : according to BUILD_PATH_PREFIX_MAP.
func EncodePrefixElement(s string) string {
	if !strings.ContainsAny(s, "%=:") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 4)
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '%':
			b.WriteString("%#")
		case '=':
			b.WriteString("%+")
		case ':':
			b.WriteString("%.")
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// ParsePrefixMap parses a BUILD_PATH_PREFIX_MAP string into an ordered slice of
// mappings (left to right). Empty colon-delimited segments are ignored.
func ParsePrefixMap(raw string) ([]PrefixMapping, error) {
	if raw == "" {
		return nil, nil
	}
	var out []PrefixMapping
	for _, item := range strings.Split(raw, ":") {
		if item == "" {
			continue
		}
		targetRaw, sourceRaw, ok := strings.Cut(item, "=")
		if !ok || strings.ContainsRune(sourceRaw, '=') {
			return nil, fmt.Errorf("%w: segment %q must contain exactly one '='", ErrInvalidPrefixMap, item)
		}
		target, err := DecodePrefixElement(targetRaw)
		if err != nil {
			return nil, err
		}
		source, err := DecodePrefixElement(sourceRaw)
		if err != nil {
			return nil, err
		}
		out = append(out, PrefixMapping{Target: target, Source: source})
	}
	return out, nil
}

// EncodePrefixMap formats mappings into a BUILD_PATH_PREFIX_MAP string.
func EncodePrefixMap(mappings []PrefixMapping) string {
	if len(mappings) == 0 {
		return ""
	}
	parts := make([]string, len(mappings))
	for i, m := range mappings {
		parts[i] = EncodePrefixElement(m.Target) + "=" + EncodePrefixElement(m.Source)
	}
	return strings.Join(parts, ":")
}

// ApplyPrefixMap rewrites path using the right-most matching mapping in
// mappings, per the BUILD_PATH_PREFIX_MAP specification.
func ApplyPrefixMap(mappings []PrefixMapping, path string) string {
	for i := len(mappings) - 1; i >= 0; i-- {
		m := mappings[i]
		if strings.HasPrefix(path, m.Source) {
			return m.Target + path[len(m.Source):]
		}
	}
	return path
}
