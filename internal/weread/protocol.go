package weread

import (
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math/rand"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	BaseURL            = "https://weread.qq.com"
	GatewayBaseURL     = "https://i.weread.qq.com"
	UserAgent          = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/135.0.0.0 Safari/537.36 Edg/135.0.0.0"
	DefaultReaderToken = "3c5c8717f3daf09iop3423zafeqoi"
	SkillVersion       = "1.0.5"
)

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// URLEncode matches JS encodeURIComponent behavior for WeRead query signing.
func URLEncode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// EncodeID implements WeRead's web reader book/chapter/timestamp obfuscation function e().
func EncodeID(val string) string {
	h := md5Hex(val)
	var chunks []string
	typeFlag := "4"
	isDigits := len(val) > 0
	for i := 0; i < len(val); i++ {
		if val[i] < '0' || val[i] > '9' {
			isDigits = false
			break
		}
	}
	if isDigits {
		typeFlag = "3"
		for i := 0; i < len(val); i += 9 {
			end := i + 9
			if end > len(val) {
				end = len(val)
			}
			n, _ := strconv.ParseInt(val[i:end], 10, 64)
			chunks = append(chunks, strconv.FormatInt(n, 16))
		}
	} else {
		var hexBuf strings.Builder
		for i := 0; i < len(val); i++ {
			fmt.Fprintf(&hexBuf, "%x", val[i])
		}
		chunks = append(chunks, hexBuf.String())
	}

	var res strings.Builder
	res.WriteString(h[:3])
	res.WriteString(typeFlag)
	res.WriteString("2")
	res.WriteString(h[len(h)-2:])
	for i, ch := range chunks {
		fmt.Fprintf(&res, "%02x%s", len(ch), ch)
		if i < len(chunks)-1 {
			res.WriteByte('g')
		}
	}
	s := res.String()
	if len(s) < 20 {
		s += h[:20-len(s)]
	}
	s += md5Hex(s)[:3]
	return s
}

func ReaderURL(bookID string, chapterUID int) string {
	u := BaseURL + "/web/reader/" + EncodeID(bookID)
	if chapterUID > 0 {
		u += "k" + EncodeID(strconv.Itoa(chapterUID))
	}
	return u
}

func NormalizeCoverURL(u string) string {
	if u == "" {
		return ""
	}
	u = strings.Replace(u, "/s_", "/t9_", 1)
	for _, pat := range []string{"/t6_", "/t7_", "/t8_", "/t5_", "/t4_"} {
		u = strings.Replace(u, pat, "/t9_", 1)
	}
	return u
}

func WebAppID(ua string) string {
	if ua == "" {
		ua = UserAgent
	}
	parts := strings.Fields(ua)
	if len(parts) > 12 {
		parts = parts[:12]
	}
	var prefix strings.Builder
	for _, p := range parts {
		prefix.WriteString(strconv.Itoa(len(p) % 10))
	}
	var hash uint32
	for i := 0; i < len(ua); i++ {
		hash = (0x83*hash + uint32(ua[i])) & 0x7fffffff
	}
	return fmt.Sprintf("wb%sh%d", prefix.String(), hash)
}

func SortedQuery(params map[string]any) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		if k != "s" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+URLEncode(jsString(params[k])))
	}
	return strings.Join(parts, "&")
}

func jsString(v any) string {
	switch x := v.(type) {
	case bool:
		if x {
			return "true"
		}
		return "false"
	case nil:
		return "null"
	default:
		return fmt.Sprint(x)
	}
}

func SignQuery(query string) string {
	var a uint32 = 0x15051505
	var b uint32 = a
	n := len(query)
	for i := n; i > 1; i -= 2 {
		a = (a ^ (uint32(query[i-1]) << uint((n-i+1)%30))) & 0x7fffffff
		b = (b ^ (uint32(query[i-2]) << uint((i-1)%30))) & 0x7fffffff
	}
	return strings.ToLower(fmt.Sprintf("%x", uint64(a)+uint64(b)))
}

func MakeContentParams(bookID string, chapterUID int, psvts string, isStyle bool) map[string]any {
	ct := time.Now().Unix()
	if EncodeID(strconv.FormatInt(ct, 10)) == psvts {
		ct++
	}
	r := rand.Intn(9999)
	st := 0
	if isStyle {
		st = 1
	}
	params := map[string]any{
		"b":           EncodeID(bookID),
		"c":           EncodeID(strconv.Itoa(chapterUID)),
		"r":           strconv.Itoa(r * r),
		"ct":          strconv.FormatInt(ct, 10),
		"ps":          psvts,
		"pc":          EncodeID(strconv.FormatInt(ct, 10)),
		"sc":          1,
		"prevChapter": false,
		"st":          st,
	}
	params["s"] = SignQuery(SortedQuery(params))
	return params
}

func MakeReadPayload(bookID string, chapterUID, chapterIdx, chapterOffset, progressPct, elapsedSec int, summary, psvts, pclts string) map[string]any {
	now := time.Now().Unix()
	pc := pclts
	if pc == "" || pc == "0" {
		pc = EncodeID(strconv.FormatInt(now, 10))
	}
	if progressPct < 0 {
		progressPct = 0
	}
	if progressPct > 100 {
		progressPct = 100
	}
	if chapterOffset < 0 {
		chapterOffset = 0
	}
	if elapsedSec < 0 {
		elapsedSec = 0
	}
	smRunes := []rune(summary)
	if len(smRunes) > 20 {
		smRunes = smRunes[:20]
	}

	ts := now*1000 + int64(rand.Intn(999))
	rn := rand.Intn(999)
	params := map[string]any{
		"appId": WebAppID(UserAgent),
		"b":     EncodeID(bookID),
		"c":     EncodeID(strconv.Itoa(chapterUID)),
		"ci":    chapterIdx,
		"co":    chapterOffset,
		"sm":    string(smRunes),
		"pr":    progressPct,
		"ct":    now,
		"ps":    psvts,
		"pc":    pc,
		"rt":    elapsedSec,
		"ts":    ts,
		"rn":    rn,
		"sg":    sha256Hex(fmt.Sprintf("%d%d%s", ts, rn, DefaultReaderToken)),
	}
	params["s"] = SignQuery(SortedQuery(params))
	return params
}

// CheckedBody verifies the 32-char uppercase MD5 prefix of a WeRead chapter shard.
func CheckedBody(respText string) (string, error) {
	if len(respText) <= 32 {
		return "", nil
	}
	expected := respText[:32]
	body := respText[32:]
	actual := strings.ToUpper(md5Hex(body))
	if actual != expected {
		return "", fmt.Errorf("chapter shard MD5 mismatch")
	}
	return body, nil
}

// DecodeContentShards combines and decodes WeRead e_0+e_1+e_3 (EPUB) or t_0+t_1 (TXT) shards.
func DecodeContentShards(shards ...string) (string, error) {
	var combined strings.Builder
	for _, s := range shards {
		if s == "" {
			continue
		}
		b, err := CheckedBody(s)
		if err != nil {
			return "", err
		}
		combined.WriteString(b)
	}
	body := combined.String()
	if len(body) <= 1 {
		return "", nil
	}
	encoded := body[1:]
	positions := swapPositions(encoded)
	restored := reverseSwaps(encoded, positions)
	return decodeURLBase64(restored), nil
}

func swapPositions(encoded string) []int {
	length := len(encoded)
	if length < 4 {
		return nil
	}
	if length < 11 {
		return []int{0, 2}
	}
	n := (length + 9) / 10
	if n > 4 {
		n = 4
	}
	var tmp strings.Builder
	for i := length - 1; i >= length-n; i-- {
		b := encoded[i]
		bin := strconv.FormatUint(uint64(b), 2)
		val, _ := strconv.ParseInt(bin, 4, 64)
		tmp.WriteString(strconv.FormatInt(val, 10))
	}
	tmpStr := tmp.String()
	m := length - n - 2
	if m <= 0 {
		return nil
	}
	step := len(strconv.Itoa(m))
	var res []int
	for i := 0; len(res) < 10 && i+step <= len(tmpStr); i += step {
		v1, _ := strconv.Atoi(tmpStr[i : i+step])
		res = append(res, v1%m)
		end2 := i + step + 1
		if end2 > len(tmpStr) {
			end2 = len(tmpStr)
		}
		if i+1 < end2 {
			v2, _ := strconv.Atoi(tmpStr[i+1 : end2])
			res = append(res, v2%m)
		}
	}
	return res
}

func reverseSwaps(encoded string, positions []int) string {
	chars := []byte(encoded)
	for i := len(positions) - 1; i >= 1; i -= 2 {
		for k := 1; k >= 0; k-- {
			left := positions[i] + k
			right := positions[i-1] + k
			if left >= 0 && left < len(chars) && right >= 0 && right < len(chars) {
				chars[left], chars[right] = chars[right], chars[left]
			}
		}
	}
	return string(chars)
}

func decodeURLBase64(data string) string {
	data = strings.ReplaceAll(data, "-", "+")
	data = strings.ReplaceAll(data, "_", "/")
	var clean strings.Builder
	clean.Grow(len(data))
	for i := 0; i < len(data); i++ {
		c := data[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '+' || c == '/' || c == '=' {
			clean.WriteByte(c)
		}
	}
	s := clean.String()
	if rem := len(s) % 4; rem != 0 {
		s += strings.Repeat("=", 4-rem)
	}
	out, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		out, _ = base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
	}
	return string(out)
}
