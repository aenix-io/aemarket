package store

import (
	"sort"

	"gopkg.in/yaml.v3"

	"github.com/aenix-io/aemarket/pkg/platform/yamlsafe"
	model "github.com/aenix-io/aemarket/pkg/sales"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// The reversible changes (pkg/sales/undo.go): undo/<yyyy>/<mm>/<id>.yaml,
// the Trash's deletes and the activity log's bulk edits.
const undoDir = "undo"

func loadUndo(d *model.Dataset, paths map[string]string, name, id string, raw []byte) error {
	var x model.UndoEntry
	if err := yaml.Unmarshal(raw, &x); err != nil {
		return err
	}
	x.ID = id
	d.CRM.Undo = append(d.CRM.Undo, x)
	paths[pathKey(undoDir, id)] = name
	return nil
}

// writesUndo are the file writes of a change's reversible entries.
func (s *Store) writesUndo(c CRMChange, newPaths map[string]string, writes *[]gitstore.FileWrite) error {
	for _, x := range c.Undo {
		k := pathKey(undoDir, x.ID)
		p := s.paths[k]
		if p == "" {
			p = newPaths[k]
		}
		if p == "" {
			p = datedPath(undoDir, x.ID, x.At)
		}
		newPaths[k] = p
		data, err := yamlsafe.Marshal(x)
		if err != nil {
			return err
		}
		*writes = append(*writes, gitstore.FileWrite{Path: p, Data: data})
	}
	for _, id := range c.DeleteUndo {
		if p := s.paths[pathKey(undoDir, id)]; p != "" {
			*writes = append(*writes, gitstore.FileWrite{Path: p})
		}
	}
	return nil
}

func (s *Store) applyUndo(c CRMChange) {
	d := &s.data.CRM
	d.Undo = upsert(d.Undo, c.Undo, func(x model.UndoEntry) string { return x.ID }, c.DeleteUndo)
	for _, id := range c.DeleteUndo {
		delete(s.paths, pathKey(undoDir, id))
	}
}

func sortUndo(d *model.Dataset) {
	sort.Slice(d.CRM.Undo, func(i, j int) bool { return d.CRM.Undo[i].ID < d.CRM.Undo[j].ID })
}
