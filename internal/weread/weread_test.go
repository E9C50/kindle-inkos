package weread

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

func TestVIDNormalizationAndAPIKeyExtract(t *testing.T) {
	if got := parseJSONVID(json.RawMessage(`521307312`)); got != "521307312" {
		t.Fatalf("numeric vid mismatch: got %q", got)
	}
	if got := parseJSONVID(json.RawMessage(`"521307312"`)); got != "521307312" {
		t.Fatalf("string vid mismatch: got %q", got)
	}
	if got := normalizeVIDString("5.21307312e+08"); got != "521307312" {
		t.Fatalf("scientific notation repair failed: got %q", got)
	}
	if got := extractAPIKeyFromJSON([]byte(`{"apikey":"sk_test_123"}`)); got != "sk_test_123" {
		t.Fatalf("extract apikey failed: got %q", got)
	}
	if got := extractAPIKeyFromJSON([]byte(`{"data":{"apiKey":"sk_nested_456"}}`)); got != "sk_nested_456" {
		t.Fatalf("extract nested apiKey failed: got %q", got)
	}
}

func TestEncodeIDAndSignQuery(t *testing.T) {
	enc := EncodeID("3300020105")
	if enc == "" || len(enc) < 10 {
		t.Fatalf("expected non-empty encoded id, got %q", enc)
	}
	// Deterministic check
	if EncodeID("3300020105") != enc {
		t.Fatalf("EncodeID must be deterministic")
	}

	// Non-numeric IDs should also encode cleanly
	encStr := EncodeID("book_abc_123")
	if encStr == "" {
		t.Fatalf("expected non-empty encoded string id")
	}

	sig1 := SignQuery("b=123&c=456&st=0")
	sig2 := SignQuery("b=123&c=456&st=0")
	if sig1 == "" || sig1 != sig2 {
		t.Fatalf("SignQuery must be deterministic non-empty hex, got %q vs %q", sig1, sig2)
	}
}

func TestDecodeContentShardsRoundTrip(t *testing.T) {
	// Synthesize a valid WeRead shard payload matching CheckedBody + DecodeContentShards
	plainHTML := `<html><body><h1>第一章 测试章节</h1><p>你好，KindleInkOS 2.0 电子墨水屏阅读器！</p><p>第二段正文测试。</p></body></html>`
	rawB64 := base64.StdEncoding.EncodeToString([]byte(plainHTML))
	urlB64 := strings.ReplaceAll(strings.ReplaceAll(strings.TrimRight(rawB64, "="), "+", "-"), "/", "_")
	// Forward-apply WeRead's swapPositions so DecodeContentShards' reverseSwaps restores exact urlB64
	positions := swapPositions(urlB64)
	chars := []byte(urlB64)
	for i := 0; i+1 < len(positions); i += 2 {
		for k := 0; k <= 1; k++ {
			left := positions[i+1] + k
			right := positions[i] + k
			if left >= 0 && left < len(chars) && right >= 0 && right < len(chars) {
				chars[left], chars[right] = chars[right], chars[left]
			}
		}
	}
	enc := "X" + string(chars)

	// Split into 3 shards and prefix each with 32-char uppercase MD5
	n := len(enc)
	s0 := enc[:n/3]
	s1 := enc[n/3 : 2*n/3]
	s2 := enc[2*n/3:]
	wrap := func(s string) string {
		h := md5.Sum([]byte(s))
		return strings.ToUpper(hex.EncodeToString(h[:])) + s
	}

	got, err := DecodeContentShards(wrap(s0), wrap(s1), wrap(s2))
	if err != nil {
		t.Fatalf("DecodeContentShards failed: %v", err)
	}
	if got != plainHTML {
		t.Fatalf("decoded mismatch:\ngot:  %q\nwant: %q", got, plainHTML)
	}

	paras := ExtractParagraphs(got, false)
	if len(paras) != 3 {
		t.Fatalf("expected 3 paragraphs, got %d: %#v", len(paras), paras)
	}
	if !paras[0].IsHeading || paras[0].Text != "第一章 测试章节" {
		t.Fatalf("unexpected heading: %#v", paras[0])
	}
	if paras[1].IsHeading || !strings.Contains(paras[1].Text, "KindleInkOS 2.0") {
		t.Fatalf("unexpected body paragraph: %#v", paras[1])
	}
}
