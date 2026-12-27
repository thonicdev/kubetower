package api

import (
	"context"
)

// fakeCustomStore answers every installed custom extra operation with one extra.
type fakeCustomStore struct{}

const fakeSum = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func (fakeCustomStore) extra(state string) CustomExtra {
	return CustomExtra{
		ID: "up-board", Name: "Up", Version: "1.0.0", Origin: "file", SHA256: fakeSum, State: state,
		Manifest: &CustomManifest{
			Queries: []CustomQuery{{ID: "up", Query: "up", Range: "1h", Step: "1m"}},
			Kinds:   []CustomKind{},
			Views:   []CustomViewDecl{{ID: "up", Title: "Up", Widget: "timeseries", Source: "up"}},
		},
	}
}

func (f fakeCustomStore) List() (CustomExtraList, error) {
	return CustomExtraList{Items: []CustomExtra{f.extra("active")}}, nil
}

func (f fakeCustomStore) Install(id, version, sum string) (CustomExtra, error) {
	if id != "up-board" || version != "1.0.0" || sum != fakeSum {
		return CustomExtra{}, ErrNotFound
	}
	return f.extra("active"), nil
}

func (f fakeCustomStore) SetEnabled(id string, on bool) (CustomExtra, error) {
	if id != "up-board" {
		return CustomExtra{}, ErrNotFound
	}
	if on {
		return f.extra("active"), nil
	}
	return f.extra("disabled"), nil
}

func (fakeCustomStore) Remove(id, version string) error {
	if id != "up-board" || version != "1.0.0" {
		return ErrNotFound
	}
	return nil
}

func (fakeCustomStore) Draw(_ context.Context, _, id, view string) (CustomView, *Failure) {
	if id != "up-board" || view != "up" {
		return CustomView{}, Absent("no such view")
	}
	return CustomView{
		ID: "up", Title: "Up", Widget: "timeseries", Min: 0, Max: 1, Start: 1000, End: 4600,
		Series: []CustomSeries{{Labels: map[string]string{"job": "api"},
			Points: []CustomPoint{{T: 1000, V: 0, X: 0, Y: 0}, {T: 4600, V: 1, X: 1, Y: 1}}}},
		Warnings: []string{"store-1 did not answer"},
	}, nil
}

func (fakeCustomStore) Preview(_ context.Context, _ string, _ []byte, query string) (CustomPreview, *Failure) {
	if query != "up" {
		return CustomPreview{}, InvalidRequest("the manifest declares no such Prometheus query")
	}
	return CustomPreview{Query: "up", Kind: "range query", Total: 1, Start: 1000, End: 4600,
		Series: []CustomPreviewSeries{{Labels: map[string]string{"job": "api"}, Samples: 61,
			Points: []CustomPreviewPoint{{T: 1000, V: 0}, {T: 4600, V: 1}}}}}, nil
}
