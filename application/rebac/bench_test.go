// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package rebac_test

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/pkg/blob/mem"
)

// newLargeBenchDB builds a database of the given number of users, which are members of 100 groups and 20 roles, the
// groups being members of the roles as well. Each role carries 10 permissions.
func newLargeBenchDB(b *testing.B, users int) *rebac.DB {
	b.Helper()

	db, err := rebac.NewDB(mem.NewBlobStore("rebac"))
	if err != nil {
		b.Fatal(err)
	}

	db.ValidateStaticRules(false)
	db.AddRule(rebac.Rule{Source: tUser, Via: tRole})
	db.AddRule(rebac.Rule{Source: tUser, Via: tGroup})
	db.AddRule(rebac.Rule{Source: tGroup, Via: tRole})

	var triples []rebac.Triple
	for r := range 20 {
		for p := range 10 {
			triples = append(triples, triple(entity(tRole, rebac.Instance(fmt.Sprintf("r%d", r))), rebac.Relation(fmt.Sprintf("perm%d", p)), tGlobal))
		}
	}

	for g := range 100 {
		triples = append(triples, triple(entity(tRole, rebac.Instance(fmt.Sprintf("r%d", g%20))), rebac.Member, entity(tGroup, rebac.Instance(fmt.Sprintf("g%d", g)))))
	}

	for u := range users {
		usr := entity(tUser, rebac.Instance(fmt.Sprintf("u%d", u)))
		triples = append(triples, triple(entity(tGroup, rebac.Instance(fmt.Sprintf("g%d", u%100))), rebac.Member, usr))
		triples = append(triples, triple(entity(tRole, rebac.Instance(fmt.Sprintf("r%d", u%20))), rebac.Member, usr))
	}

	if err := db.PutAll(func(yield func(rebac.Triple, error) bool) {
		for _, t := range triples {
			if !yield(t, nil) {
				return
			}
		}
	}); err != nil {
		b.Fatal(err)
	}

	return db
}

func BenchmarkQuery(b *testing.B) {
	db := newBenchDB(b)
	q := rebac.Select().Where().Source().Is(tRole, "editor").Where().Relation().Has(rebac.Member)

	b.ReportAllocs()
	for b.Loop() {
		n := 0
		for _, err := range db.Query(q) {
			if err != nil {
				b.Fatal(err)
			}
			n++
		}

		if n != 301 {
			b.Fatalf("unexpected members: %d", n)
		}
	}
}

func BenchmarkContains(b *testing.B) {
	db := newBenchDB(b)
	tr := triple(entity(tRole, "editor"), rebac.Member, entity(tUser, "u1"))

	b.ReportAllocs()
	for b.Loop() {
		if ok, _ := db.Contains(tr); !ok {
			b.Fatal("missing triple")
		}
	}
}

// BenchmarkWrite measures single writes into a database of 20.000 users: without reads in between and with a read
// after every write, which is the worst case for a copy-on-write index.
func BenchmarkWrite(b *testing.B) {
	db := newLargeBenchDB(b, 20_000)
	probe := triple(entity(tUser, "u42"), "perm3", tGlobal)

	for _, read := range []bool{false, true} {
		b.Run(fmt.Sprintf("read-between=%v", read), func(b *testing.B) {
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				tr := triple(entity(tGroup, rebac.Instance(fmt.Sprintf("g%d", i%100))), rebac.Member, entity(tUser, rebac.Instance(fmt.Sprintf("u%d", (i+1)%20_000))))
				i++
				if err := db.Put(tr); err != nil {
					b.Fatal(err)
				}

				if read {
					if ok, _ := db.Resolve(probe); !ok {
						b.Fatal("resolve failed")
					}
				}

				if err := db.Delete(tr); err != nil {
					b.Fatal(err)
				}

				if read {
					if ok, _ := db.Resolve(probe); !ok {
						b.Fatal("resolve failed")
					}
				}
			}
		})
	}
}

// BenchmarkResolveUnderWrites measures parallel permission checks in a database of 20.000 users, while another
// goroutine writes all the time.
func BenchmarkResolveUnderWrites(b *testing.B) {
	db := newLargeBenchDB(b, 20_000)
	probe := triple(entity(tUser, "u42"), "perm3", tGlobal)

	var stop atomic.Bool
	var writer sync.WaitGroup
	writer.Add(1)
	go func() {
		defer writer.Done()
		tr := triple(entity(tGroup, "g7"), rebac.Member, entity(tUser, "writer"))
		for !stop.Load() {
			_ = db.Put(tr)
			_ = db.Delete(tr)
		}
	}()

	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if ok, _ := db.Resolve(probe); !ok {
				b.Error("resolve failed")
				return
			}
		}
	})

	stop.Store(true)
	writer.Wait()
}
