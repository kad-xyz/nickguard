// Package file provides a rule source that reads CSV rule files from a file
// or a directory.
//
// The source is polled: a caller (normally Guard.Run) asks for Version at
// every PollInterval and calls Load when the version changes. The version is
// a SHA-256 hash of the file names and contents, so the source works with
// any way of replacing files, including the symlink swap Kubernetes uses to
// update a mounted ConfigMap.
package file

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kad-xyz/nickguard/rule"
)

// DefaultInterval is the poll interval used when WithInterval is not given.
const DefaultInterval = 10 * time.Second

// Source reads rules from a CSV file or from the *.csv files of a directory.
// It holds no mutable state and is safe for concurrent use.
type Source struct {
	path     string
	interval time.Duration
}

// Option configures a Source.
type Option func(*Source)

// WithInterval sets how often the source should be polled for changes.
// Non-positive values are ignored.
func WithInterval(d time.Duration) Option {
	return func(s *Source) {
		if d > 0 {
			s.interval = d
		}
	}
}

// New returns a source for path, which is either a rule file or a directory.
//
// In a directory, the *.csv files at the first level are read in
// lexicographic order of their names, so a later file forms a later layer.
// Files and directories whose name starts with "." are skipped, as are
// subdirectories. New does no I/O; a missing path is reported by Load and
// Version.
func New(path string, opts ...Option) *Source {
	s := &Source{path: path, interval: DefaultInterval}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// Name identifies the source.
func (s *Source) Name() string {
	if s == nil {
		return "file:"
	}
	return "file:" + s.path
}

// PollInterval returns how often the source should be polled.
func (s *Source) PollInterval() time.Duration {
	if s == nil {
		return DefaultInterval
	}
	return s.interval
}

// Version returns a hex SHA-256 hash of the names and contents of the rule
// files. It changes whenever a file is added, removed, renamed or edited.
func (s *Source) Version(ctx context.Context) (string, error) {
	files, err := s.read(ctx)
	if err != nil {
		return "", err
	}
	return version(files), nil
}

// Load reads and parses the rule files. Rules are returned in file order.
// A directory without *.csv files yields no rules and no error. Parse errors
// name the file and the line.
func (s *Source) Load(ctx context.Context) ([]rule.Rule, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	files, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	var (
		rules []rule.Rule
		errs  []error
	)
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rs, err := rule.ParseCSV(bytes.NewReader(f.data))
		if err != nil {
			errs = append(errs, fileErrors(f.path, err)...)
			continue
		}
		rules = append(rules, rs...)
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return rules, nil
}

// ruleFile is the content of one rule file.
type ruleFile struct {
	name string // base name, used in the version hash
	path string // full path, used in error messages
	data []byte
}

// read returns the contents of the rule files in load order.
func (s *Source) read(ctx context.Context) ([]ruleFile, error) {
	if s == nil {
		return nil, errors.New("file source: nil source")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := os.Stat(s.path)
	if err != nil {
		return nil, fmt.Errorf("file source: %w", err)
	}
	if !info.IsDir() {
		data, err := readFile(ctx, s.path)
		if err != nil {
			return nil, err
		}
		return []ruleFile{{name: filepath.Base(s.path), path: s.path, data: data}}, nil
	}

	entries, err := os.ReadDir(s.path) // sorted by name
	if err != nil {
		return nil, fmt.Errorf("file source: %w", err)
	}
	var files []ruleFile
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || !strings.EqualFold(filepath.Ext(name), ".csv") {
			continue
		}
		p := filepath.Join(s.path, name)
		// Stat follows symlinks: ConfigMap entries are links into ..data.
		fi, err := os.Stat(p)
		if err != nil {
			return nil, fmt.Errorf("file source: %w", err)
		}
		if !fi.Mode().IsRegular() {
			continue
		}
		data, err := readFile(ctx, p)
		if err != nil {
			return nil, err
		}
		files = append(files, ruleFile{name: name, path: p, data: data})
	}
	return files, nil
}

// readFile reads a whole file, stopping early if ctx is cancelled.
func readFile(ctx context.Context, path string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("file source: %w", err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(ctxReader{ctx: ctx, r: f})
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, fmt.Errorf("file source: %s: %w", path, err)
	}
	return data, nil
}

// ctxReader fails reads once its context is done.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// version hashes file names and contents. Each field is length-prefixed so
// that different file sets cannot produce the same byte stream.
func version(files []ruleFile) string {
	h := sha256.New()
	var n [8]byte
	for _, f := range files {
		binary.BigEndian.PutUint64(n[:], uint64(len(f.name)))
		h.Write(n[:])
		h.Write([]byte(f.name))
		binary.BigEndian.PutUint64(n[:], uint64(len(f.data)))
		h.Write(n[:])
		h.Write(f.data)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// fileErrors prefixes each error joined in err with the file path, keeping
// the original errors reachable through errors.As.
func fileErrors(path string, err error) []error {
	var parts []error
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		parts = j.Unwrap()
	} else {
		parts = []error{err}
	}
	out := make([]error, 0, len(parts))
	for _, e := range parts {
		out = append(out, fmt.Errorf("%s: %w", path, e))
	}
	return out
}
