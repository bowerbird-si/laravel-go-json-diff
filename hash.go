package jsondiff

import (
	"crypto/md5" //nolint:gosec // Matches swaggest/json-diff JsonHash non-cryptographic structural digest.
	"strconv"
	"strings"
)

// Hasher computes structural XOR hashes over JSON values for unordered
// equality and array rearrangement.
//
// A constructed [*Hasher] holds immutable configuration and is safe for
// concurrent [Hasher.XorHash] calls.
//
// The digest is non-cryptographic (using MD5 + bytewise XOR to match
// Swaggest\JsonDiff\JsonHash::xorHash byte-for-byte) and must never be used
// for security, authentication, or integrity checks.
// PHP equivalent: Swaggest\JsonDiff\JsonHash.
type Hasher struct {
	flags  DiffOption
	limits Limits
}

// NewHasher creates a [Hasher] configured with the given options.
// PHP equivalent: new Swaggest\JsonDiff\JsonHash($options).
func NewHasher(opts ...Option) (*Hasher, error) {
	cfg, err := resolveDiffConfig(opts)
	if err != nil {
		return nil, err
	}
	return &Hasher{
		flags:  cfg.flags,
		limits: cfg.limits,
	}, nil
}

// XorHash computes the structural hash of data at optional base path (defaults
// to ""). The output matches Swaggest\JsonDiff\JsonHash::xorHash byte-for-byte.
// PHP equivalent: Swaggest\JsonDiff\JsonHash::xorHash.
func (h *Hasher) XorHash(data any, path ...string) ([]byte, error) {
	if h == nil {
		return nil, fmtInvalidNil("Hasher")
	}
	if err := h.limits.Validate(); err != nil {
		return nil, err
	}
	basePath := ""
	if len(path) > 0 {
		basePath = path[0]
		if len(basePath) > h.limits.MaxPathLength {
			return nil, ErrPathTooLong
		}
	}
	b := newBudget(h.limits)
	norm, err := normalizeValue(data, b, 0)
	if err != nil {
		return nil, err
	}
	// Fresh budget for hash buffer materialization so temporary hash buffers
	// cannot exceed MaxDocumentBytes or MaxNodes.
	hb := newBudget(h.limits)
	return h.xorHashNormalized(norm, basePath, hb, 0)
}

func (h *Hasher) xorHashNormalized(data any, path string, b *budget, depth int) ([]byte, error) {
	if err := b.checkDepth(depth); err != nil {
		return nil, err
	}
	if len(path) > h.limits.MaxPathLength {
		return nil, ErrPathTooLong
	}
	if err := b.chargeWork(1); err != nil {
		return nil, err
	}

	switch node := data.(type) {
	case *Object:
		if node == nil {
			if err := b.chargeBytes(len(path)); err != nil {
				return nil, err
			}
			return phpXorPad(nil, []byte(path)), nil
		}
		uriFragment := (h.flags & JSONURIFragmentID) != 0
		var xorHash []byte
		for _, e := range node.entries {
			propPath := path + "/" + EscapeSegment(e.Key, uriFragment)
			if len(propPath) > h.limits.MaxPathLength {
				return nil, ErrPathTooLong
			}
			childHash, err := h.xorHashNormalized(e.Value, propPath, b, depth+1)
			if err != nil {
				return nil, err
			}
			keyMD5 := md5.Sum([]byte(e.Key)) //nolint:gosec // PHP parity digest.
			propLen := len(propPath) + len(keyMD5) + len(childHash)
			if err := b.chargeBytes(propLen); err != nil {
				return nil, err
			}
			propHash := make([]byte, 0, propLen)
			propHash = append(propHash, propPath...)
			propHash = append(propHash, keyMD5[:]...)
			propHash = append(propHash, childHash...)
			xorHash = phpXorPad(xorHash, propHash)
		}
		return xorHash, nil

	case []any:
		if node == nil {
			if err := b.chargeBytes(len(path)); err != nil {
				return nil, err
			}
			return phpXorPad(nil, []byte(path)), nil
		}
		var xorHash []byte
		rearrange := (h.flags & RearrangeArrays) != 0
		for i, item := range node {
			itemPath := path + "/" + strconv.Itoa(i)
			if len(itemPath) > h.limits.MaxPathLength {
				return nil, ErrPathTooLong
			}
			childHash, err := h.xorHashNormalized(item, itemPath, b, depth+1)
			if err != nil {
				return nil, err
			}
			if rearrange {
				itemLen := len(path) + len(childHash)
				if err := b.chargeBytes(itemLen); err != nil {
					return nil, err
				}
				itemHash := make([]byte, 0, itemLen)
				itemHash = append(itemHash, path...)
				itemHash = append(itemHash, childHash...)
				xorHash = phpXorPad(xorHash, itemHash)
			} else {
				rawLen := len(itemPath) + len(childHash)
				if err := b.chargeBytes(rawLen); err != nil {
					return nil, err
				}
				raw := make([]byte, 0, rawLen)
				raw = append(raw, itemPath...)
				raw = append(raw, childHash...)
				sum := md5.Sum(raw) //nolint:gosec // PHP parity digest.
				xorHash = phpXorPad(xorHash, sum[:])
			}
		}
		return xorHash, nil

	default:
		scalarStr := phpScalarString(data)
		if err := b.chargeBytes(len(path) + len(scalarStr)); err != nil {
			return nil, err
		}
		s := path + scalarStr
		return phpXorPad(nil, []byte(s)), nil
	}
}

// phpXorPad replicates PHP's:
//
//	if (strlen($xorHash) < strlen($s)) {
//	    $xorHash = str_pad($xorHash, strlen($s)); // default pad is 0x20 ' '
//	}
//	$xorHash ^= $s; // truncates to min(len($xorHash), len($s))
func phpXorPad(xorHash, s []byte) []byte {
	if len(xorHash) < len(s) {
		padded := make([]byte, len(s))
		copy(padded, xorHash)
		for i := len(xorHash); i < len(s); i++ {
			padded[i] = ' '
		}
		xorHash = padded
	}
	n := min(len(xorHash), len(s))
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		out[i] = xorHash[i] ^ s[i]
	}
	return out
}

// phpScalarString matches PHP's (string)$scalar conversion for JSON primitives,
// including PHP's uppercase exponent float formatting (e.g. 1.0E+20, 1.0E-5).
func phpScalarString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case bool:
		if x {
			return "1"
		}
		return ""
	case string:
		return x
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return phpFormatFloat(x)
	default:
		return ""
	}
}

// phpFormatFloat formats float64 matching PHP's default precision=14 string
// cast: uppercase 'E', ".0" before 'E' when the mantissa has no decimal point,
// and unpadded single-digit exponents (e.g., "1.0E-5" instead of "1E-05").
func phpFormatFloat(x float64) string {
	s := strconv.FormatFloat(x, 'G', 14, 64)
	eIdx := strings.IndexByte(s, 'E')
	if eIdx == -1 {
		return s
	}
	mantissa := s[:eIdx]
	exp := s[eIdx+1:] // e.g. "+14", "-05"
	if !strings.ContainsRune(mantissa, '.') {
		mantissa += ".0"
	}
	if len(exp) == 3 && (exp[0] == '+' || exp[0] == '-') && exp[1] == '0' {
		exp = exp[:1] + exp[2:]
	}
	return mantissa + "E" + exp
}
