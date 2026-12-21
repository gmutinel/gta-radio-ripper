package rip

import (
	"bufio"
	"encoding/json"
	"os"
	"sync"
)

// State remembers which outputs were completed and with which parameters
// (the key), as an append-only JSON-lines log that survives crashes.
type State struct {
	mu   sync.Mutex
	path string
	f    *os.File
	done map[string]string // relative output path -> key
}

type stateLine struct {
	Path string `json:"p"`
	Key  string `json:"k"`
}

func OpenState(path string) (*State, error) {
	s := &State{path: path, done: map[string]string{}}
	lines := 0
	if f, err := os.Open(path); err == nil {
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			var l stateLine
			if json.Unmarshal(sc.Bytes(), &l) == nil && l.Path != "" {
				s.done[l.Path] = l.Key
				lines++
			}
		}
		f.Close()
	}
	if lines > 2*len(s.done)+100 {
		s.compact()
	}
	return s, nil
}

func (s *State) compact() {
	tmp := s.path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return
	}
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	for p, k := range s.done {
		enc.Encode(stateLine{p, k})
	}
	if w.Flush() == nil && f.Close() == nil {
		os.Rename(tmp, s.path)
	}
}

func (s *State) Done(rel, key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.done[rel] == key
}

func (s *State) Mark(rel, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f == nil {
		f, err := os.OpenFile(s.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return err
		}
		s.f = f
	}
	b, _ := json.Marshal(stateLine{rel, key})
	if _, err := s.f.Write(append(b, '\n')); err != nil {
		return err
	}
	s.done[rel] = key
	return nil
}

func (s *State) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f != nil {
		return s.f.Close()
	}
	return nil
}
