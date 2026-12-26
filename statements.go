// statements.go: MariaDB's answers about a client's DDL, lookups and tables.
// mariadbd leaves the foreign keys in DDL to the storage engine, and keeps a
// UNIQUE key on a long column as an index on a hidden hash column.
package engine

import (
	"strings"

	"google.golang.org/protobuf/proto"

	storage "github.com/virtual-db/vdb-mysql-storage"
	"github.com/virtual-db/vdb-mysql-storage/mysqldef"
	"github.com/virtual-db/vdb-mysql-storage/protocol"

	"github.com/virtual-db/vdb-mariadb-engine/host"
)

// BeforeDDL refuses a client's change that would break a foreign key.
func (m mariadb) BeforeDDL(c storage.DDL, tables storage.Tables) error {
	if !c.ForeignKeyChecks {
		return nil
	}
	switch c.Kind {
	case storage.DDLCreate:
		return checkKeys(nil, c.New, tables)
	case storage.DDLAlter:
		return checkKeys(c.Old, c.New, tables)
	case storage.DDLDrop, storage.DDLTruncate:
		return m.unreferenced(c.Old, c.WholeDatabase, tables)
	case storage.DDLRename:
		if len(tables.Referencing(c.Old)) > 0 {
			return refused(c.Old.ID, "renaming a table a foreign key references is not supported")
		}
	}
	return nil
}

// unreferenced refuses to drop or truncate a table another table's foreign key
// references, as InnoDB does. The tables of a database being dropped whole do
// not count.
func (m mariadb) unreferenced(parent *host.TableDef, dropped string, tables storage.Tables) error {
	for _, r := range tables.Referencing(parent) {
		if r.Table.ID == parent.ID || (dropped != "" && strings.EqualFold(mysqldef.DB(&r.Table), dropped)) {
			continue
		}
		return &storage.ForeignKeyError{Code: storage.RowIsReferenced,
			Constraint: storage.ForeignKeyDetail(&r.Table, r.ForeignKey, m.ForeignKeyAction),
			Msg:        "Cannot delete or update a parent row: a foreign key constraint fails"}
	}
	return nil
}

// checkKeys refuses a new definition that would leave a foreign key without
// the index it needs: the child's index of each key def has, the parent and
// its unique key of each key def adds, and the unique key each other table's
// key references in it. old is the current definition, or nil.
func checkKeys(old, def *host.TableDef, tables storage.Tables) error {
	had := map[string]bool{}
	if old != nil {
		for _, f := range mysqldef.Tab(old).ForeignKeys {
			had[strings.ToLower(f.Name)] = true
		}
	}
	for _, f := range mysqldef.Tab(def).ForeignKeys {
		if ix := def.Index(f.ChildIndex); ix == nil || !leads(ix.Columns, f.Columns) {
			return refused(def.ID, "foreign key "+f.Name+" needs an index on its columns")
		}
		if had[strings.ToLower(f.Name)] {
			continue
		}
		parent := *def
		if !references(f, def) {
			p, ok := tables.TableByName(mysqldef.NS(f.ParentDB), f.ParentTable)
			if !ok {
				return refused(def.ID, "foreign key "+f.Name+" references a table that does not exist")
			}
			parent = p
		}
		if _, ok := mysqldef.ParentIndex(&parent, f); !ok || len(f.Columns) != len(f.ParentColumns) {
			return refused(def.ID, "foreign key "+f.Name+" references columns that are not a unique key")
		}
	}
	if old == nil {
		return nil
	}
	for _, r := range tables.Referencing(old) {
		if r.Table.ID == old.ID {
			continue // checked above, by its own definition
		}
		if _, ok := mysqldef.ParentIndex(def, r.ForeignKey); !ok {
			return refused(def.ID, "foreign key "+r.ForeignKey.Name+" of table "+r.Table.Name+" needs the key this change removes")
		}
	}
	return nil
}

func refused(t host.TableID, msg string) error {
	return &host.Error{Code: host.ErrRefused, Table: t, Msg: msg}
}

func leads(index, cols []uint16) bool {
	if len(index) < len(cols) {
		return false
	}
	for i, c := range cols {
		if index[i] != c {
			return false
		}
	}
	return true
}

func references(f mysqldef.ForeignKey, t *host.TableDef) bool {
	return strings.EqualFold(f.ParentDB, mysqldef.DB(t)) && strings.EqualFold(f.ParentTable, t.Name)
}

// sourceColumns returns the columns a long UNIQUE key's values are for, which
// vdb.so sends as the index's own bytes (an IndexDef with only columns); nil
// for every other index.
func sourceColumns(t *host.TableDef, index host.IndexID) []uint16 {
	ix := t.Index(index)
	if ix == nil {
		return nil
	}
	var d protocol.IndexDef
	if proto.Unmarshal(mysqldef.Idx(ix).Engine, &d) != nil {
		return nil
	}
	var out []uint16
	for _, c := range d.Columns {
		out = append(out, uint16(c))
	}
	return out
}

// Lookup reads a long UNIQUE key by its real columns. The read is the server's
// duplicate check before it writes the row: as in InnoDB, a second transaction
// that writes the same value waits here, then reads the newest committed rows.
func (mariadb) Lookup(t *host.TableDef, index host.IndexID, lock storage.LockMode) storage.LookupPlan {
	if cols := sourceColumns(t, index); cols != nil {
		return storage.LookupPlan{Columns: cols, Lock: protocol.LockMode_LOCK_EXCLUSIVE, LockKeys: true}
	}
	return storage.LookupPlan{Lock: lock}
}

// TableData gives vdb.so the table's foreign keys, which mariadbd asks its
// storage engine for: a TableDefinition with only foreign_keys.
func (mariadb) TableData(t *host.TableDef) []byte {
	var d protocol.TableDefinition
	for _, f := range mysqldef.Tab(t).ForeignKeys {
		p := &protocol.ForeignKeyDef{Name: f.Name, ParentDb: f.ParentDB, ParentTable: f.ParentTable, ParentColumns: f.ParentColumns,
			OnDelete: uint32(f.OnDelete), OnUpdate: uint32(f.OnUpdate), ChildIndex: uint32(f.ChildIndex)}
		for _, c := range f.Columns {
			p.Columns = append(p.Columns, uint32(c))
		}
		d.ForeignKeys = append(d.ForeignKeys, p)
	}
	b, err := proto.MarshalOptions{Deterministic: true}.Marshal(&d)
	if err != nil {
		return nil
	}
	return b
}
