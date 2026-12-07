// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ndb_test

import (
	"context"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.wdy.de/nago/pkg/ndb"
	"go.wdy.de/nago/pkg/ndb/msgstore"
	"go.wdy.de/nago/pkg/ndb/tsdb"
)

// TestDB_Snapshot: a snapshot of a database holds every engine instance with its marker and without its lock, and an
// instance of a kind, which no engine of the process implements, as it is.
func TestDB_Snapshot(t *testing.T) {
	root := t.TempDir()
	db, err := ndb.Open(root, ndb.Options{})
	if err != nil {
		t.Fatal(err)
	}

	defer db.Close()

	events, err := db.Engine("events", ndb.EngineOptions{Kind: msgstore.EngineKind, Config: msgstore.Options{}})
	if err != nil {
		t.Fatal(err)
	}

	msgs := events.(ndb.MessageEngine).Messages()
	var trace [16]byte
	for _, payload := range []string{"one", "two", "three"} {
		if _, err := msgs.Append("order", trace, []byte(payload)); err != nil {
			t.Fatal(err)
		}
	}

	metrics, err := db.Engine("metrics", ndb.EngineOptions{Kind: tsdb.EngineKind, Config: tsdb.Options{}})
	if err != nil {
		t.Fatal(err)
	}

	col, err := metrics.(interface{ DB() *tsdb.DB }).DB().Column("plant", "power", tsdb.Schema{Scheme: tsdb.SchemeDecimal})
	if err != nil {
		t.Fatal(err)
	}

	for i := range int64(10) {
		if err := col.PutI64(i, i*i); err != nil {
			t.Fatal(err)
		}
	}

	// an instance of an engine, which this process does not know
	foreign := filepath.Join(root, "foreign")
	if err := os.MkdirAll(foreign, 0700); err != nil {
		t.Fatal(err)
	}

	for name, content := range map[string]string{".engine": "unknown", ".lock": "", "data.bin": "foreign data"} {
		if err := os.WriteFile(filepath.Join(foreign, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}

	dst := t.TempDir()
	var names []string
	err = db.Snapshot(context.Background(), func(name string, size int64, r io.Reader) error {
		names = append(names, name)
		target := filepath.Join(dst, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}

		buf, err := io.ReadAll(r)
		if err != nil {
			return err
		}

		return os.WriteFile(target, buf, 0600)
	})

	if err != nil {
		t.Fatal(err)
	}

	for _, name := range names {
		if filepath.Base(name) == ".lock" {
			t.Fatalf("lock in the snapshot: %s", name)
		}
	}

	for _, name := range []string{"events/.engine", "metrics/.engine", "foreign/.engine", "foreign/data.bin"} {
		if !slices.Contains(names, name) {
			t.Fatalf("%s is missing in %q", name, names)
		}
	}

	restored, err := ndb.Open(dst, ndb.Options{})
	if err != nil {
		t.Fatal(err)
	}

	defer restored.Close()

	rEvents, err := restored.LookupEngine("events")
	if err != nil || rEvents.IsNone() {
		t.Fatalf("events: %v %v", rEvents, err)
	}

	var payloads []string
	for _, msg := range rEvents.Unwrap().(ndb.MessageEngine).Messages().Replay(nil, 1, math.MaxUint64) {
		payloads = append(payloads, string(msg.Payload))
	}

	if !slices.Equal(payloads, []string{"one", "two", "three"}) {
		t.Fatalf("messages: %q", payloads)
	}

	rMetrics, err := restored.LookupEngine("metrics")
	if err != nil || rMetrics.IsNone() {
		t.Fatalf("metrics: %v %v", rMetrics, err)
	}

	rCol, ok, err := rMetrics.Unwrap().(interface{ DB() *tsdb.DB }).DB().LookupColumn("plant", "power")
	if err != nil || !ok {
		t.Fatalf("column: %v %v", ok, err)
	}

	count, err := rCol.Count()
	if err != nil || count != 10 {
		t.Fatalf("points: %d %v", count, err)
	}
}
