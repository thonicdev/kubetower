package web

import (
	"fmt"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/fieldpath"
)

// columnsKey is the kind a column write names and the store key it goes to:
// the same, one layout for every cluster.
func (p apiPrefs) columnsKey(kind string) (string, string, error) {
	if err := columnKind(kind); err != nil {
		return "", "", err
	}
	return kind, kind, nil
}

// ExportColumns is every layout as a file.
func (p apiPrefs) ExportColumns() ([]byte, error) {
	return p.s.columns.Export()
}

// ImportColumns reads an export, judging each kind and custom column as a
// column write would: a kind the console keeps columns for, fields that parse
// and read no Secret's values. An earlier export's per-cluster layouts are
// folded into the shared ones.
func (p apiPrefs) ImportColumns(file []byte, apply bool) (api.ColumnImport, error) {
	changes, err := p.s.columns.Import(file, apply, func(kind string, fields []string) error {
		if err := columnKind(kind); err != nil {
			return err
		}
		for _, spec := range fields {
			field, err := fieldpath.Parse(spec)
			if err != nil {
				return err
			}
			if isSecretKind(kind) && fieldpath.ReadsSecretData(field.Path) {
				return fmt.Errorf("%s reads a Secret's values", field.Path)
			}
		}
		return nil
	})
	if err != nil {
		// A file refused is ErrInvalid, one applied and not saved ErrNotSaved.
		return api.ColumnImport{}, storeAnswer(err)
	}
	out := api.ColumnImport{Changes: make([]api.ColumnChange, 0, len(changes)), Applied: apply}
	for _, c := range changes {
		out.Changes = append(out.Changes, api.ColumnChange{Kind: c.Kind, What: c.What})
	}
	return out, nil
}
