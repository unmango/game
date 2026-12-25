// Package ledger stores progress as an append-only file of events. State is
// the fold of the file, so nothing a player has earned can be reduced.
package ledger

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/unmango/game/num"
)

// FileName is the ledger file inside a data directory.
const FileName = "ledger.jsonl"

// ErrInvalid is returned by Append for an event the ledger refuses to record.
var ErrInvalid = errors.New("ledger: invalid event")

// Event is one increase of the value at a path.
type Event struct {
	Path  string
	Time  time.Time
	Delta num.Number
}

// record is the form of an Event on disk, one JSON object per line.
type record struct {
	Path     string    `json:"path"`
	Time     time.Time `json:"time"`
	Mantissa float64   `json:"mantissa"`
	Exponent int64     `json:"exponent"`
}

// Ledger is an open ledger file and the fold of its events.
// It is safe for concurrent use.
type Ledger struct {
	mu     sync.RWMutex
	file   *os.File
	size   int64
	totals map[string]num.Number
	// broken is set when a failed append could not be removed from the file.
	broken error
}

// Open opens the ledger in dir, creating both if needed, and folds the events
// already recorded.
func Open(dir string) (*Ledger, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, FileName), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	l := &Ledger{file: f, totals: map[string]num.Number{}}
	l.size, err = scan(f, func(e Event) bool {
		l.totals[e.Path] = l.totals[e.Path].Add(e.Delta)
		return true
	})
	// A crash mid-append leaves a partial last line that no caller was told
	// succeeded. Dropping it keeps the next event from joining onto it.
	if err == nil {
		err = f.Truncate(l.size)
	}
	// A new file or directory survives a crash only once its entry in the
	// directory above is synced.
	if err == nil {
		err = errors.Join(syncDir(dir), syncDir(filepath.Dir(dir)))
	}
	if err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return l, nil
}

// Append records e. Once it returns nil the event survives a crash or restart.
func (l *Ledger) Append(e Event) error {
	d := num.New(e.Delta.Mantissa, e.Delta.Exponent)
	switch {
	case e.Path == "" || !utf8.ValidString(e.Path):
		return fmt.Errorf("%w: path must be non-empty UTF-8", ErrInvalid)
	case e.Time.IsZero():
		return fmt.Errorf("%w: no time", ErrInvalid)
	case !(d.Mantissa > 0) || math.IsInf(d.Mantissa, 0):
		return fmt.Errorf("%w: delta must be positive and finite", ErrInvalid)
	}
	line, err := json.Marshal(record{e.Path, e.Time.UTC(), d.Mantissa, d.Exponent})
	if err != nil {
		return err
	}
	line = append(line, '\n')

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.broken != nil {
		return l.broken
	}
	if _, err = l.file.WriteAt(line, l.size); err == nil {
		err = l.file.Sync()
	}
	if err != nil {
		// Bytes left past size would corrupt the line a later append writes.
		if terr := l.file.Truncate(l.size); terr != nil {
			l.broken = fmt.Errorf("ledger: needs a restart: %w", errors.Join(err, terr))
			return l.broken
		}
		return err
	}
	l.size += int64(len(line))
	l.totals[e.Path] = l.totals[e.Path].Add(d)
	return nil
}

// Fold returns the sum of every delta recorded at path.
func (l *Ledger) Fold(path string) num.Number {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.totals[path]
}

// Events yields the events recorded so far, in the order they were appended.
func (l *Ledger) Events() iter.Seq2[Event, error] {
	return func(yield func(Event, error) bool) {
		l.mu.RLock()
		size := l.size
		l.mu.RUnlock()
		_, err := scan(io.NewSectionReader(l.file, 0, size), func(e Event) bool {
			return yield(e, nil)
		})
		if err != nil {
			yield(Event{}, err)
		}
	}
}

// Close closes the ledger file.
func (l *Ledger) Close() error {
	return l.file.Close()
}

// scan calls yield for each complete line of r until yield returns false, and
// returns the number of bytes those lines occupy. A last line with no newline
// is left uncounted.
func scan(r io.Reader, yield func(Event) bool) (int64, error) {
	br := bufio.NewReader(r)
	var n int64
	for {
		line, err := br.ReadBytes('\n')
		if err == io.EOF {
			return n, nil
		}
		if err != nil {
			return n, err
		}
		var rec record
		if err := json.Unmarshal(line, &rec); err != nil {
			return n, fmt.Errorf("ledger: event at byte %d: %w", n, err)
		}
		n += int64(len(line))
		if !yield(Event{rec.Path, rec.Time, num.Number{Mantissa: rec.Mantissa, Exponent: rec.Exponent}}) {
			return n, nil
		}
	}
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}
