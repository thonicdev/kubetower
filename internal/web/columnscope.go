package web

import (
	"fmt"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/columns"
	"github.com/thonicdev/kubetower/internal/fieldpath"
)

// A kind's columns, per cluster (#283): a cluster may keep its own layout of a
// kind, which stands in for the shared one there (internal/columns/scope.go).

// columnsKey splits a column write's kind, `kind` or `kind@cluster`
// (api.ScopedKind), into the kind its titles come from and the store key the
// write goes to: the cluster's own layout when it keeps one, the shared
// layout otherwise. A cluster this console does not serve is refused.
func (p apiPrefs) columnsKey(scoped string) (kind, key string, err error) {
	kind, cluster, has := columns.SplitKey(scoped)
	if err := columnKind(kind); err != nil {
		return "", "", err
	}
	if !has {
		return kind, kind, nil
	}
	if cluster, err = p.columnsCluster(cluster); err != nil {
		return "", "", err
	}
	return kind, p.s.columns.Key(kind, cluster), nil
}

// columnsCluster is the context a column write names, resolved as a URL's
// cluster is; one the kubeconfig does not hold is refused.
func (p apiPrefs) columnsCluster(name string) (string, error) {
	if p.s.clusters == nil {
		return "", fmt.Errorf("%w: no cluster manager", api.ErrInvalid)
	}
	cluster, ok := p.s.clusters.Resolve(name)
	if !ok {
		return "", fmt.Errorf("%w: %q is not a cluster of this console", api.ErrInvalid, name)
	}
	return cluster, nil
}

// SetColumnScope gives cluster its own layout of kind, or takes it away.
func (p apiPrefs) SetColumnScope(kind, cluster string, own bool) error {
	if err := columnKind(kind); err != nil {
		return err
	}
	cluster, err := p.columnsCluster(cluster)
	if err != nil {
		return err
	}
	if err := p.s.columns.SetOwnLayout(kind, cluster, own); err != nil {
		return storeAnswer(err)
	}
	return nil
}

// ExportColumns is every layout as a file.
func (p apiPrefs) ExportColumns() ([]byte, error) {
	return p.s.columns.Export()
}

// ImportColumns reads an export, judging each kind and custom column as a
// column write would: a kind the console keeps columns for, fields that parse
// and read no Secret's values. A cluster the kubeconfig no longer holds is
// kept: the file may come from another machine.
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
		out.Changes = append(out.Changes, api.ColumnChange{Kind: c.Kind, Cluster: c.Cluster, What: c.What})
	}
	return out, nil
}
