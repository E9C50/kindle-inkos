package reader

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type BookProgress struct {
	BookID       string    `json:"book_id"`
	Title        string    `json:"title"`
	ChapterIdx   int       `json:"chapter_idx"` // 0-based index into catalog
	ChapterUID   int       `json:"chapter_uid"`
	PageIdx      int       `json:"page_idx"`
	CharOffset   int       `json:"char_offset"`
	ProgressPct  int       `json:"progress_pct"`
	LastOpenedAt time.Time `json:"last_opened_at"`
}

type PersistedState struct {
	Style      StyleConfig             `json:"style"`
	LastBookID string                  `json:"last_book_id,omitempty"`
	Books      map[string]BookProgress `json:"books"`
}

type StateStore struct {
	mu    sync.Mutex
	path  string
	state PersistedState
}

func NewStateStore(cacheDir string) *StateStore {
	if cacheDir == "" {
		cacheDir = "./cache"
	}
	st := &StateStore{
		path: filepath.Join(cacheDir, "reader_state.json"),
		state: PersistedState{
			Style: DefaultStyle(),
			Books: map[string]BookProgress{},
		},
	}
	st.load()
	return st
}

func (s *StateStore) load() {
	b, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var ps PersistedState
	if json.Unmarshal(b, &ps) == nil {
		ps.Style.Normalize()
		if ps.Books == nil {
			ps.Books = map[string]BookProgress{}
		}
		s.state = ps
	}
}

func (s *StateStore) saveLocked() {
	_ = os.MkdirAll(filepath.Dir(s.path), 0755)
	if b, err := json.MarshalIndent(s.state, "", "  "); err == nil {
		tmp := s.path + ".tmp"
		if os.WriteFile(tmp, b, 0644) == nil {
			_ = os.Rename(tmp, s.path)
		}
	}
}

func (s *StateStore) Style() StyleConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Style
}

func (s *StateStore) SetStyle(cfg StyleConfig) {
	cfg.Normalize()
	s.mu.Lock()
	s.state.Style = cfg
	s.saveLocked()
	s.mu.Unlock()
}

func (s *StateStore) LastBookID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.LastBookID
}

func (s *StateStore) GetProgress(bookID string) (BookProgress, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.state.Books[bookID]
	return p, ok
}

func (s *StateStore) SaveProgress(p BookProgress) {
	if p.BookID == "" {
		return
	}
	p.LastOpenedAt = time.Now()
	s.mu.Lock()
	if s.state.Books == nil {
		s.state.Books = map[string]BookProgress{}
	}
	s.state.Books[p.BookID] = p
	s.state.LastBookID = p.BookID
	s.saveLocked()
	s.mu.Unlock()
}
