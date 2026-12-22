package weread

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Session struct {
	UserName    string            `json:"user_name"`
	UserVID     string            `json:"user_vid"`
	APIKey      string            `json:"api_key"`
	Cookies     map[string]string `json:"cookies"`
	Fingerprint string            `json:"fingerprint"`
	LoginAt     time.Time         `json:"login_at"`
}

func (s Session) LoggedIn() bool {
	return s.APIKey != "" || (s.Cookies["wr_vid"] != "" && s.Cookies["wr_skey"] != "")
}

type Book struct {
	BookID         string  `json:"book_id"`
	Title          string  `json:"title"`
	Author         string  `json:"author"`
	CoverURL       string  `json:"cover_url,omitempty"`
	CoverPath      string  `json:"cover_path,omitempty"`
	ProgressPct    int     `json:"progress_pct"`
	LastReadTime   int64   `json:"last_read_time"`
	Format         string  `json:"format,omitempty"` // "epub" | "txt" | "local" | "demo"
	LocalPath      string  `json:"local_path,omitempty"`
	PSVTS          string  `json:"psvts,omitempty"`
	PCLTS          string  `json:"pclts,omitempty"`
	CurrentChapUID int     `json:"current_chap_uid,omitempty"`
	CurrentPage    int     `json:"current_page,omitempty"`
	CachedChapters int     `json:"cached_chapters,omitempty"`
}

type Chapter struct {
	ChapterUID int    `json:"chapterUid"`
	ChapterIdx int    `json:"chapterIdx"`
	Title      string `json:"title"`
	WordCount  int    `json:"wordCount"`
	Level      int    `json:"level"`
}

type ChapterContent struct {
	BookID     string      `json:"book_id"`
	ChapterUID int         `json:"chapter_uid"`
	Title      string      `json:"title"`
	Paragraphs []Paragraph `json:"paragraphs"`
	FetchedAt  time.Time   `json:"fetched_at"`
}

type QRSession struct {
	UID     string
	QRURL   string
	Cookies map[string]string
}

type Client struct {
	mu       sync.Mutex
	http     *http.Client
	cacheDir string
	session  Session
}

func NewClient(httpClient *http.Client, cacheDir string) *Client {
	if cacheDir == "" {
		cacheDir = "./cache"
	}
	c := &Client{
		http:     httpClient,
		cacheDir: filepath.Join(cacheDir, "weread"),
		session:  Session{Cookies: map[string]string{}},
	}
	_ = os.MkdirAll(c.cacheDir, 0755)
	c.loadSession()
	if c.session.Fingerprint == "" {
		buf := make([]byte, 16)
		_, _ = rand.Read(buf)
		c.session.Fingerprint = hex.EncodeToString(buf)
	}
	return c
}

func (c *Client) SetHTTPClient(httpClient *http.Client) {
	c.mu.Lock()
	c.http = httpClient
	c.mu.Unlock()
}

func (c *Client) Session() Session {
	c.mu.Lock()
	defer c.mu.Unlock()
	cp := c.session
	cp.Cookies = copyMap(c.session.Cookies)
	return cp
}

func (c *Client) Logout() {
	c.mu.Lock()
	fp := c.session.Fingerprint
	c.session = Session{Cookies: map[string]string{}, Fingerprint: fp}
	c.mu.Unlock()
	c.saveSession()
}

// SetCredentials allows manual API Key + optional raw Cookie string entry from Web Config Portal.
func (c *Client) SetCredentials(apiKey, rawCookie string) {
	c.mu.Lock()
	if c.session.Cookies == nil {
		c.session.Cookies = map[string]string{}
	}
	if strings.TrimSpace(apiKey) != "" {
		c.session.APIKey = strings.TrimSpace(apiKey)
	}
	if strings.TrimSpace(rawCookie) != "" {
		for _, part := range strings.Split(rawCookie, ";") {
			kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
			if len(kv) == 2 && kv[0] != "" {
				c.session.Cookies[kv[0]] = kv[1]
			}
		}
		if vid := c.session.Cookies["wr_vid"]; vid != "" {
			c.session.UserVID = vid
		}
	}
	if c.session.UserName == "" && c.session.LoggedIn() {
		c.session.UserName = "微信读书用户"
	}
	c.session.LoginAt = time.Now()
	c.mu.Unlock()
	c.saveSession()
}

func (c *Client) sessionPath() string {
	return filepath.Join(c.cacheDir, "session.json")
}

func (c *Client) loadSession() {
	b, err := os.ReadFile(c.sessionPath())
	if err != nil {
		return
	}
	var s Session
	if json.Unmarshal(b, &s) == nil {
		if s.Cookies == nil {
			s.Cookies = map[string]string{}
		}
		// Auto-repair legacy scientific-notation user_vid (e.g. "5.21307312e+08" -> "521307312")
		fixed := false
		if norm := normalizeVIDString(s.UserVID); norm != s.UserVID {
			s.UserVID = norm
			fixed = true
		}
		if norm := normalizeVIDString(s.Cookies["wr_vid"]); norm != s.Cookies["wr_vid"] {
			s.Cookies["wr_vid"] = norm
			fixed = true
		}
		c.session = s
		if fixed {
			c.saveSession()
		}
	}
}

func normalizeVIDString(s string) string {
	s = strings.TrimSpace(strings.Trim(s, `"`))
	if s == "" || s == "null" {
		return ""
	}
	if strings.ContainsAny(s, "eE.") {
		if f, err := strconv.ParseFloat(s, 64); err == nil && f > 0 && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return strconv.FormatInt(int64(math.Round(f)), 10)
		}
	}
	return s
}

func parseJSONVID(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return ""
	}
	if strings.HasPrefix(s, `"`) {
		var unq string
		if json.Unmarshal(raw, &unq) == nil {
			return normalizeVIDString(unq)
		}
	}
	return normalizeVIDString(s)
}

func extractAPIKeyFromJSON(body []byte) string {
	var top map[string]any
	if json.Unmarshal(body, &top) != nil {
		return ""
	}
	for _, k := range []string{"apikey", "apiKey", "api_key", "key"} {
		if v, ok := top[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	if data, ok := top["data"].(map[string]any); ok {
		for _, k := range []string{"apikey", "apiKey", "api_key", "key"} {
			if v, ok := data[k].(string); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

func (c *Client) saveSession() {
	c.mu.Lock()
	s := c.session
	c.mu.Unlock()
	_ = os.MkdirAll(c.cacheDir, 0755)
	if b, err := json.MarshalIndent(s, "", "  "); err == nil {
		_ = os.WriteFile(c.sessionPath(), b, 0600)
	}
}

// ============================================================================
// 1. OFFICIAL QR LOGIN (weread-skills + getLoginUid + getLoginInfo + apikeyGet)
// ============================================================================

func (c *Client) StartQRLogin(ctx context.Context) (*QRSession, error) {
	c.mu.Lock()
	fp := c.session.Fingerprint
	c.mu.Unlock()

	cookies := map[string]string{"wr_fp": fp}
	// Step 1: visit /r/weread-skills to establish initial session cookies
	_, hdr1, err := c.doRaw(ctx, http.MethodGet, BaseURL+"/r/weread-skills", nil, map[string]string{
		"Accept":  "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
		"Referer": BaseURL + "/",
		"Cookie":  formatCookieHeader(cookies),
	})
	if err != nil {
		return nil, fmt.Errorf("打开微信读书登录页失败: %w", err)
	}
	mergeSetCookies(cookies, hdr1)

	// Step 2: GET /api/auth/getLoginUid
	body2, hdr2, err := c.doRaw(ctx, http.MethodGet, BaseURL+"/api/auth/getLoginUid", nil, map[string]string{
		"Referer": BaseURL + "/r/weread-skills",
		"Cookie":  formatCookieHeader(cookies),
	})
	if err != nil {
		return nil, fmt.Errorf("获取二维码 UID 失败: %w", err)
	}
	mergeSetCookies(cookies, hdr2)

	var resp struct {
		UID string `json:"uid"`
	}
	if err := json.Unmarshal(body2, &resp); err != nil || resp.UID == "" {
		return nil, fmt.Errorf("微信读书未返回有效登录 UID")
	}

	return &QRSession{
		UID:     resp.UID,
		QRURL:   BaseURL + "/web/confirm?uid=" + URLEncode(resp.UID),
		Cookies: cookies,
	}, nil
}

// PollQRLogin returns (loggedIn, statusHint, err).
func (c *Client) PollQRLogin(ctx context.Context, qs *QRSession) (bool, string, error) {
	if qs == nil || qs.UID == "" {
		return false, "", fmt.Errorf("无效二维码会话")
	}
	u := BaseURL + "/api/auth/getLoginInfo?uid=" + URLEncode(qs.UID) + "&otp="
	body, hdr, err := c.doRaw(ctx, http.MethodGet, u, nil, map[string]string{
		"Referer": BaseURL + "/r/weread-skills",
		"Cookie":  formatCookieHeader(qs.Cookies),
	})
	if err != nil {
		return false, "等待扫码...", nil
	}
	mergeSetCookies(qs.Cookies, hdr)

	var info struct {
		Succeed      bool            `json:"succeed"`
		Expired      bool            `json:"expired"`
		Scanned      bool            `json:"scanned"`
		LogicCode    string          `json:"logicCode"`
		WebLoginVid  json.RawMessage `json:"webLoginVid"`
		AccessToken  string          `json:"accessToken"`
		RefreshToken string          `json:"refreshToken"`
	}
	if err := json.Unmarshal(body, &info); err != nil {
		return false, "等待扫码...", nil
	}
	if info.Expired || info.LogicCode == "LOGIN_TIMEOUT" {
		return false, "二维码已过期", fmt.Errorf("二维码已过期，请重新生成")
	}
	if info.LogicCode == "NEED_OTP" {
		return false, "需手机验证码（请在手机端重试或配置页填 API Key）", fmt.Errorf("当前登录触发短信验证，请重新扫码或在配网页填入 Skill API Key")
	}
	if !info.Succeed {
		if info.Scanned {
			return false, "已扫码，请在手机微信点击确认登录...", nil
		}
		return false, "请使用手机微信扫描上方二维码", nil
	}

	vid := parseJSONVID(info.WebLoginVid)
	if vid == "" || info.AccessToken == "" {
		return false, "", fmt.Errorf("登录响应缺少账号凭证 (vid=%q)", vid)
	}
	log.Printf("[WeRead] QR login confirmed for exact vid=%s", vid)

	cookies := copyMap(qs.Cookies)
	cookies["wr_vid"] = vid
	cookies["wr_skey"] = info.AccessToken
	cookies["wr_ql"] = "0"
	if info.RefreshToken != "" {
		cookies["wr_rt"] = URLEncode(info.RefreshToken)
	}

	userName, apiKey := c.fetchUserAndAPIKey(ctx, cookies, vid, info.AccessToken)

	c.mu.Lock()
	c.session = Session{
		UserName:    userName,
		UserVID:     vid,
		APIKey:      apiKey,
		Cookies:     cookies,
		Fingerprint: c.session.Fingerprint,
		LoginAt:     time.Now(),
	}
	c.mu.Unlock()
	c.saveSession()

	if apiKey == "" {
		return true, "登录成功但未读到 Skill Key（请点「同步书架」重试或在配网页填入）", nil
	}
	return true, "欢迎回来，" + userName + "（已自动获取官方 Skill Key）", nil
}

func (c *Client) fetchUserAndAPIKey(ctx context.Context, cookies map[string]string, vid, skey string) (string, string) {
	userName := "微信读书用户"
	for attempt := 0; attempt < 3; attempt++ {
		authHdr := map[string]string{
			"Referer": BaseURL + "/r/weread-skills",
			"Cookie":  formatCookieHeader(cookies),
			"X-Vid":   vid,
			"X-Skey":  skey,
		}
		uBody, uHdr, err := c.doRaw(ctx, http.MethodGet, BaseURL+"/api/userInfo?userVid="+URLEncode(vid), nil, authHdr)
		if err == nil {
			mergeSetCookies(cookies, uHdr)
			var uResp struct {
				Name string `json:"name"`
			}
			if json.Unmarshal(uBody, &uResp) == nil && uResp.Name != "" {
				userName = uResp.Name
			}
			log.Printf("[WeRead] userInfo ok: name=%s", userName)
			break
		}
		log.Printf("[WeRead] userInfo attempt %d failed: %v", attempt+1, err)
		time.Sleep(500 * time.Millisecond)
	}

	apiKey := ""
	for attempt := 0; attempt < 3; attempt++ {
		authHdr := map[string]string{
			"Referer": BaseURL + "/r/weread-skills",
			"Cookie":  formatCookieHeader(cookies),
			"X-Vid":   vid,
			"X-Skey":  skey,
		}
		kBody, kHdr, err := c.doRaw(ctx, http.MethodGet, BaseURL+"/api/skills/apikeyGet?only_show=1", nil, authHdr)
		if err == nil {
			mergeSetCookies(cookies, kHdr)
			if k := extractAPIKeyFromJSON(kBody); k != "" {
				apiKey = k
				log.Printf("[WeRead] apikeyGet ok (len=%d)", len(apiKey))
				break
			}
			log.Printf("[WeRead] apikeyGet attempt %d returned empty key (body len=%d)", attempt+1, len(kBody))
		} else {
			log.Printf("[WeRead] apikeyGet attempt %d failed: %v", attempt+1, err)
		}
		time.Sleep(500 * time.Millisecond)
	}
	return userName, apiKey
}

// EnsureAPIKey tries to recover the official Skill API Key using existing cookies
// (handy when upgrading from an older session or after generating the key in the app).
func (c *Client) EnsureAPIKey(ctx context.Context) error {
	sess := c.Session()
	if sess.APIKey != "" {
		return nil
	}
	vid := normalizeVIDString(sess.UserVID)
	if vid == "" {
		vid = normalizeVIDString(sess.Cookies["wr_vid"])
	}
	skey := sess.Cookies["wr_skey"]
	if vid == "" || skey == "" {
		return fmt.Errorf("未获取到微信读书 Skill API Key（请重新扫码登录）")
	}
	cookies := copyMap(sess.Cookies)
	cookies["wr_vid"] = vid
	name, key := c.fetchUserAndAPIKey(ctx, cookies, vid, skey)
	if key == "" {
		return fmt.Errorf("未获取到微信读书 Skill API Key（请重新扫码登录）")
	}
	c.mu.Lock()
	c.session.UserVID = vid
	if name != "" && name != "微信读书用户" {
		c.session.UserName = name
	}
	c.session.APIKey = key
	c.session.Cookies = cookies
	c.mu.Unlock()
	c.saveSession()
	return nil
}

// ============================================================================
// 2. OFFICIAL GATEWAY & BOOKSHELF SYNC (/api/agent/gateway -> /shelf/sync)
// ============================================================================

func (c *Client) gateway(ctx context.Context, apiName string, params map[string]any) ([]byte, error) {
	sess := c.Session()
	if sess.APIKey == "" {
		if err := c.EnsureAPIKey(ctx); err != nil {
			return nil, err
		}
		sess = c.Session()
	}
	if sess.APIKey == "" {
		return nil, fmt.Errorf("未获取到微信读书 Skill API Key")
	}
	payload := map[string]any{
		"api_name":      apiName,
		"skill_version": SkillVersion,
	}
	for k, v := range params {
		payload[k] = v
	}
	raw, _ := json.Marshal(payload)
	body, _, err := c.doRaw(ctx, http.MethodPost, GatewayBaseURL+"/api/agent/gateway", raw, map[string]string{
		"Content-Type":  "application/json;charset=UTF-8",
		"Origin":        BaseURL,
		"Referer":       BaseURL + "/",
		"Authorization": "Bearer " + sess.APIKey,
	})
	return body, err
}

func (c *Client) SyncShelf(ctx context.Context) ([]Book, error) {
	body, err := c.gateway(ctx, "/shelf/sync", nil)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Books []struct {
			BookID string `json:"bookId"`
			Title  string `json:"title"`
			Author string `json:"author"`
			Cover  string `json:"cover"`
		} `json:"books"`
		BookProgress []struct {
			BookID         string `json:"bookId"`
			Progress       int    `json:"progress"`
			ReadUpdateTime int64  `json:"readUpdateTime"`
			ChapterUID     int    `json:"chapterUid"`
		} `json:"bookProgress"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("解析书架失败: %w", err)
	}

	progMap := map[string]struct {
		pct    int
		ts     int64
		chUID  int
	}{}
	for _, p := range resp.BookProgress {
		progMap[p.BookID] = struct {
			pct   int
			ts    int64
			chUID int
		}{p.Progress, p.ReadUpdateTime, p.ChapterUID}
	}

	books := make([]Book, 0, len(resp.Books))
	for _, b := range resp.Books {
		if strings.HasPrefix(b.BookID, "MP_WXS_") || b.Title == "" {
			continue
		}
		pm := progMap[b.BookID]
		bk := Book{
			BookID:         b.BookID,
			Title:          b.Title,
			Author:         b.Author,
			CoverURL:       NormalizeCoverURL(b.Cover),
			ProgressPct:    pm.pct,
			LastReadTime:   pm.ts,
			CurrentChapUID: pm.chUID,
		}
		bk.CoverPath = filepath.Join(c.cacheDir, "covers", safeName(b.BookID)+".img")
		books = append(books, bk)
	}

	sort.Slice(books, func(i, j int) bool {
		return books[i].LastReadTime > books[j].LastReadTime
	})

	// Cache shelf metadata locally
	if data, err := json.MarshalIndent(books, "", "  "); err == nil {
		_ = os.WriteFile(filepath.Join(c.cacheDir, "shelf.json"), data, 0644)
	}

	// Best-effort download first 12 covers in background-friendly pass
	_ = os.MkdirAll(filepath.Join(c.cacheDir, "covers"), 0755)
	for i := 0; i < len(books) && i < 12; i++ {
		if books[i].CoverURL == "" {
			continue
		}
		if _, err := os.Stat(books[i].CoverPath); err == nil {
			continue
		}
		if imgBytes, _, err := c.doRaw(ctx, http.MethodGet, books[i].CoverURL, nil, map[string]string{
			"Accept":  "*/*",
			"Referer": BaseURL + "/",
		}); err == nil && len(imgBytes) > 256 {
			_ = os.WriteFile(books[i].CoverPath, imgBytes, 0644)
		}
	}

	return books, nil
}

func (c *Client) LoadCachedShelf() []Book {
	b, err := os.ReadFile(filepath.Join(c.cacheDir, "shelf.json"))
	if err != nil {
		return nil
	}
	var books []Book
	if json.Unmarshal(b, &books) != nil {
		return nil
	}
	return books
}

// ============================================================================
// 3. CHAPTER CATALOG, CONTENT FETCH & PROGRESS REPORTING
// ============================================================================

func (c *Client) FetchCatalog(ctx context.Context, bookID string) ([]Chapter, error) {
	catPath := filepath.Join(c.cacheDir, "books", safeName(bookID), "catalog.json")
	payload, _ := json.Marshal(map[string]any{"bookIds": []string{bookID}})
	body, err := c.postWithCookies(ctx, BaseURL+"/web/book/chapterInfos", payload, ReaderURL(bookID, 0))
	if err != nil {
		// Offline fallback to cached catalog
		if b, rerr := os.ReadFile(catPath); rerr == nil {
			var cached []Chapter
			if json.Unmarshal(b, &cached) == nil && len(cached) > 0 {
				return cached, nil
			}
		}
		return nil, err
	}

	var resp struct {
		Data []struct {
			BookID  string    `json:"bookId"`
			Updated []Chapter `json:"updated"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("解析目录失败: %w", err)
	}
	var out []Chapter
	for _, rec := range resp.Data {
		if rec.BookID == bookID || len(resp.Data) == 1 {
			for _, ch := range rec.Updated {
				if ch.Title == "封面" && ch.WordCount == 0 {
					continue
				}
				out = append(out, ch)
			}
			break
		}
	}
	if len(out) > 0 {
		_ = os.MkdirAll(filepath.Dir(catPath), 0755)
		if b, err := json.MarshalIndent(out, "", "  "); err == nil {
			_ = os.WriteFile(catPath, b, 0644)
		}
	}
	return out, nil
}

var (
	rePSVTS = regexp.MustCompile(`"psvts"\s*:\s*"([^"]+)"`)
	rePCLTS = regexp.MustCompile(`"pclts"\s*:\s*"([^"]+)"`)
)

func (c *Client) ensureReaderTokens(ctx context.Context, book *Book, chapterUID int) error {
	url := ReaderURL(book.BookID, chapterUID)
	sess := c.Session()
	body, hdr, err := c.doRaw(ctx, http.MethodGet, url, nil, map[string]string{
		"Accept":  "text/html,application/xhtml+xml,*/*",
		"Referer": BaseURL + "/",
		"Cookie":  formatCookieHeader(sess.Cookies),
	})
	if err != nil {
		return err
	}
	c.mergeSessionCookies(hdr)
	htmlStr := string(body)
	if m := rePSVTS.FindStringSubmatch(htmlStr); len(m) > 1 {
		book.PSVTS = m[1]
	}
	if m := rePCLTS.FindStringSubmatch(htmlStr); len(m) > 1 {
		book.PCLTS = m[1]
	}
	if book.PSVTS == "" {
		// Attempt cookie renewal once and retry
		_ = c.RenewCookie(ctx)
		sess = c.Session()
		body2, hdr2, err2 := c.doRaw(ctx, http.MethodGet, url, nil, map[string]string{
			"Accept":  "text/html,application/xhtml+xml,*/*",
			"Referer": BaseURL + "/",
			"Cookie":  formatCookieHeader(sess.Cookies),
		})
		if err2 == nil {
			c.mergeSessionCookies(hdr2)
			if m := rePSVTS.FindStringSubmatch(string(body2)); len(m) > 1 {
				book.PSVTS = m[1]
			}
			if m := rePCLTS.FindStringSubmatch(string(body2)); len(m) > 1 {
				book.PCLTS = m[1]
			}
		}
	}
	if book.PSVTS == "" {
		return fmt.Errorf("未获取到章节读取令牌（请重新扫码登录）")
	}
	return nil
}

func (c *Client) FetchChapterContent(ctx context.Context, book *Book, ch Chapter) (*ChapterContent, error) {
	chPath := filepath.Join(c.cacheDir, "books", safeName(book.BookID), fmt.Sprintf("ch_%d.json", ch.ChapterUID))
	if b, err := os.ReadFile(chPath); err == nil {
		var cached ChapterContent
		if json.Unmarshal(b, &cached) == nil && len(cached.Paragraphs) > 0 {
			return &cached, nil
		}
	}

	if err := c.ensureReaderTokens(ctx, book, ch.ChapterUID); err != nil {
		return nil, err
	}

	fetchShard := func(endpoint string) (string, error) {
		params := MakeContentParams(book.BookID, ch.ChapterUID, book.PSVTS, strings.Contains(endpoint, "/e_2"))
		raw, _ := json.Marshal(params)
		b, err := c.postWithCookies(ctx, BaseURL+endpoint, raw, ReaderURL(book.BookID, ch.ChapterUID))
		if err != nil {
			return "", err
		}
		txt := string(b)
		if txt == "{}" {
			return "", fmt.Errorf("empty shard")
		}
		return txt, nil
	}

	var decoded string
	var isPlain bool

	if book.Format == "txt" {
		t0, err := fetchShard("/web/book/chapter/t_0")
		if err != nil {
			return nil, err
		}
		t1, _ := fetchShard("/web/book/chapter/t_1")
		decoded, err = DecodeContentShards(t0, t1)
		if err != nil {
			return nil, err
		}
		isPlain = true
	} else {
		e0, err := fetchShard("/web/book/chapter/e_0")
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(e0, "{") && strings.Contains(e0, `"bookId"`) {
			book.Format = "txt"
			t0, err := fetchShard("/web/book/chapter/t_0")
			if err != nil {
				return nil, err
			}
			t1, _ := fetchShard("/web/book/chapter/t_1")
			decoded, err = DecodeContentShards(t0, t1)
			if err != nil {
				return nil, err
			}
			isPlain = true
		} else {
			book.Format = "epub"
			e1, err := fetchShard("/web/book/chapter/e_1")
			if err != nil {
				return nil, err
			}
			e3, err := fetchShard("/web/book/chapter/e_3")
			if err != nil {
				return nil, err
			}
			decoded, err = DecodeContentShards(e0, e1, e3)
			if err != nil {
				return nil, err
			}
		}
	}

	paras := ExtractParagraphs(decoded, isPlain)
	if len(paras) == 0 {
		paras = []Paragraph{{Text: "（本章暂无文字内容或为纯图片章节）"}}
	}
	res := &ChapterContent{
		BookID:     book.BookID,
		ChapterUID: ch.ChapterUID,
		Title:      ch.Title,
		Paragraphs: paras,
		FetchedAt:  time.Now(),
	}
	_ = os.MkdirAll(filepath.Dir(chPath), 0755)
	if b, err := json.Marshal(res); err == nil {
		_ = os.WriteFile(chPath, b, 0644)
	}
	return res, nil
}

func (c *Client) ReportReadProgress(ctx context.Context, book Book, ch Chapter, offset, progressPct, elapsedSec int, summary string) error {
	if book.PSVTS == "" || !c.Session().LoggedIn() {
		return nil
	}
	payload := MakeReadPayload(book.BookID, ch.ChapterUID, ch.ChapterIdx, offset, progressPct, elapsedSec, summary, book.PSVTS, book.PCLTS)
	raw, _ := json.Marshal(payload)
	_, err := c.postWithCookies(ctx, BaseURL+"/web/book/read", raw, ReaderURL(book.BookID, ch.ChapterUID))
	return err
}

func (c *Client) RenewCookie(ctx context.Context) error {
	raw := []byte(`{"rq":"%2Fweb%2Fbook%2Fread","ql":false}`)
	_, err := c.postWithCookies(ctx, BaseURL+"/web/login/renewal", raw, BaseURL+"/")
	return err
}

// ============================================================================
// HTTP & COOKIE HELPERS
// ============================================================================

func (c *Client) postWithCookies(ctx context.Context, url string, body []byte, referer string) ([]byte, error) {
	sess := c.Session()
	resp, hdr, err := c.doRaw(ctx, http.MethodPost, url, body, map[string]string{
		"Content-Type": "application/json;charset=UTF-8",
		"Origin":       BaseURL,
		"Referer":      referer,
		"Cookie":       formatCookieHeader(sess.Cookies),
	})
	if err == nil {
		c.mergeSessionCookies(hdr)
	}
	return resp, err
}

func (c *Client) doRaw(ctx context.Context, method, url string, body []byte, headers map[string]string) ([]byte, http.Header, error) {
	var r io.Reader
	if len(body) > 0 {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, r)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	for k, v := range headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	c.mu.Lock()
	hc := c.http
	c.mu.Unlock()
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if err != nil {
		return nil, resp.Header, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return data, resp.Header, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return data, resp.Header, nil
}

func (c *Client) mergeSessionCookies(hdr http.Header) {
	if hdr == nil {
		return
	}
	setCookies := hdr.Values("Set-Cookie")
	if len(setCookies) == 0 {
		return
	}
	c.mu.Lock()
	if c.session.Cookies == nil {
		c.session.Cookies = map[string]string{}
	}
	mergeSetCookies(c.session.Cookies, hdr)
	c.mu.Unlock()
	c.saveSession()
}

func mergeSetCookies(jar map[string]string, hdr http.Header) {
	for _, sc := range hdr.Values("Set-Cookie") {
		first := strings.SplitN(sc, ";", 2)[0]
		kv := strings.SplitN(strings.TrimSpace(first), "=", 2)
		if len(kv) == 2 && kv[0] != "" {
			jar[kv[0]] = kv[1]
		}
	}
}

func formatCookieHeader(jar map[string]string) string {
	if len(jar) == 0 {
		return ""
	}
	keys := make([]string, 0, len(jar))
	for k := range jar {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+jar[k])
	}
	return strings.Join(parts, "; ")
}

func copyMap(src map[string]string) map[string]string {
	dst := make(map[string]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func safeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "book"
	}
	return b.String()
}
