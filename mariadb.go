// Package engine — mariadb.go: MariaDB's answers to the storage library.
package engine

import (
	_ "embed"
	"encoding/json"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	storage "github.com/virtual-db/vdb-mysql-storage"
)

type mariadb struct{ release string }

var _ storage.Dialect = mariadb{}

// SessionParams bounds each Source statement's run time.
func (mariadb) SessionParams(s storage.SourceSettings) map[string]string {
	return map[string]string{"max_statement_time": strconv.FormatFloat(s.RequestTimeout.Seconds(), 'f', 3, 64)}
}

// ExplainRows returns the first "rows" in an EXPLAIN document.
func (mariadb) ExplainRows(doc []byte) (uint64, error) {
	var v any
	if err := json.Unmarshal(doc, &v); err != nil {
		return 0, err
	}
	return findRows(v), nil
}

func findRows(v any) uint64 {
	switch x := v.(type) {
	case map[string]any:
		if n, ok := x["rows"].(float64); ok {
			return uint64(n)
		}
		for _, y := range x {
			if n := findRows(y); n > 0 {
				return n
			}
		}
	case []any:
		for _, y := range x {
			if n := findRows(y); n > 0 {
				return n
			}
		}
	}
	return 0
}

// ForeignKeyAction writes the words as MariaDB's error messages do: NO ACTION
// is written out and RESTRICT left out.
func (mariadb) ForeignKeyAction(a storage.FKAction) string {
	switch a {
	case storage.FKCascade:
		return "CASCADE"
	case storage.FKSetNull:
		return "SET NULL"
	case storage.FKNoAction:
		return "NO ACTION"
	}
	return ""
}

// LockRules: MariaDB checks a locking read against the transaction's snapshot
// (innodb_snapshot_isolation) and keeps secondary-index locks.
func (mariadb) LockRules() storage.LockRules {
	return storage.LockRules{SnapshotIsolation: true, KeepSecondaryLocks: true}
}

//go:embed proven.yaml
var provenYAML []byte

//go:embed pushdown.yaml
var pushdownYAML []byte

type release struct {
	Order    []string `yaml:"order"`
	Equality []string `yaml:"equality"`
}

// longest returns the listed prefix of v that is longest, or "".
func longest[T any](m map[string]T, v string) string {
	best := ""
	for r := range m {
		if strings.HasPrefix(v, r) && len(r) > len(best) {
			best = r
		}
	}
	return best
}

func proven() map[string]release {
	var f struct {
		Releases map[string]release `yaml:"releases"`
	}
	if err := yaml.Unmarshal(provenYAML, &f); err != nil {
		return nil
	}
	return f.Releases
}

// CollationsProven reports whether the collation proof suite's results
// (proven.yaml) cover a MariaDB release. vdb-mariadb's image build fails
// without them: on an unproven release every non-binary string index would
// read whole tables.
func CollationsProven(release string) bool { return longest(proven(), release) != "" }

// ProvenCollations returns the release's lists.
func (m mariadb) ProvenCollations() (order, equality []string) {
	p := proven()
	r := p[longest(p, m.release)]
	return r.Order, r.Equality
}

// PushdownConditions reads the pushdown certification suite's allowlist.
func (mariadb) PushdownConditions(sourceVersion string) (operators, functions []string) {
	var f struct {
		Versions map[string]struct {
			Operators []string `yaml:"operators"`
			Functions []string `yaml:"functions"`
		} `yaml:"versions"`
	}
	if err := yaml.Unmarshal(pushdownYAML, &f); err != nil {
		return nil, nil
	}
	e := f.Versions[longest(f.Versions, sourceVersion)]
	return e.Operators, e.Functions
}
