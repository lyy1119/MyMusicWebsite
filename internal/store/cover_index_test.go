package store

import (
	"os"
	"testing"
)

func TestCoverIndexUpgrade(t *testing.T) {
	schema, err := os.ReadFile("../../schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"fresh", "old", "missing"} {
		t.Run(mode, func(t *testing.T) {
			st := newEntriesStore(t)
			ctx := t.Context()
			uid, fid := mkUserAndFile(t, st, "cover")
			_, other := mkUserAndFile(t, st, "new")
			e, err := st.CreateEntry(ctx, Entry{ID: "entry", Kind: "song", Title: "test", Visibility: "global", Status: "ready", OwnerID: uid}, []NewRelation{
				{FileID: fid, Role: "audio", Quality: "hq", Source: "upload"},
				{FileID: fid, Role: "cover_medium", Source: "upload"},
			})
			if err != nil {
				t.Fatal(err)
			}
			exec := func(q string) {
				t.Helper()
				if _, err := st.db.ExecContext(ctx, q); err != nil {
					t.Fatal(err)
				}
			}
			medium := NewRelation{FileID: other, Role: "cover_medium", Source: "extracted"}
			if mode != "fresh" {
				exec("DROP INDEX ux_relations_single")
				exec("DROP INDEX ux_relations_audio")
				if mode == "old" {
					exec("CREATE UNIQUE INDEX ux_relations_single ON media_relations(entry_id,role) WHERE role IN ('video','cover_large','cover_small')")
					exec("CREATE UNIQUE INDEX ux_relations_audio ON media_relations(entry_id,quality) WHERE role='audio'")
				}
				if err := st.AddRelation(ctx, e.ID, medium); err != nil {
					t.Fatal(err)
				}
				exec("UPDATE media_relations SET created_at=123 WHERE role='cover_medium'")
			} else if err := st.AddRelation(ctx, e.ID, medium); err != ErrConflict {
				t.Fatalf("fresh duplicate: %v", err)
			}
			for i := 0; i < 2; i++ {
				if err := st.Migrate(ctx, string(schema)); err != nil {
					t.Fatal(err)
				}
				if err := st.AddRelation(ctx, e.ID, medium); err != ErrConflict {
					t.Fatalf("duplicate after migration: %v", err)
				}
				f, err := st.GetFile(ctx, fid)
				if err != nil {
					t.Fatal(err)
				}
				want := int64(1)
				if mode == "fresh" {
					want = 2
				}
				if f.RefCount != want {
					t.Fatalf("shared references: %d want %d", f.RefCount, want)
				}
			}
			if err := st.AddRelation(ctx, e.ID, NewRelation{FileID: other, Role: "audio", Quality: "hq", Source: "transcoded"}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestReplaceCoverSetRollbackAndBackfill(t *testing.T) {
	st := newEntriesStore(t)
	ctx := t.Context()
	uid, old := mkUserAndFile(t, st, "old")
	_, next := mkUserAndFile(t, st, "next")
	_, medium := mkUserAndFile(t, st, "medium")
	e, err := st.CreateEntry(ctx, Entry{ID: "entry", Kind: "song", Title: "test", Visibility: "global", Status: "ready", OwnerID: uid}, []NewRelation{
		{FileID: old, Role: "audio", Quality: "hq", Source: "upload"},
		{FileID: old, Role: "cover_large", Source: "upload"},
		{FileID: medium, Role: "cover_medium", Source: "upload"},
		{FileID: old, Role: "cover_small", Source: "upload"},
	})
	if err != nil {
		t.Fatal(err)
	}
	refs := func(id string, want int64) {
		t.Helper()
		f, err := st.GetFile(ctx, id)
		if err != nil || f.RefCount != want {
			t.Fatalf("%s refs=%d want %d, err=%v", id, f.RefCount, want, err)
		}
	}
	large := NewRelation{FileID: next, Role: "cover_large", Source: "replaced"}
	if err := st.ReplaceCoverRelations(ctx, e.ID, []NewRelation{large, {FileID: "missing", Role: "cover_medium", Source: "replaced"}}); err == nil {
		t.Fatal("expected foreign key failure")
	}
	refs(old, 3)
	refs(medium, 1)
	refs(next, 0)
	if err := st.ReplaceCoverRelations(ctx, e.ID, []NewRelation{large}); err != nil {
		t.Fatal(err)
	}
	refs(old, 1)
	refs(medium, 0)
	refs(next, 1)
	for i, c := range []struct {
		id   string
		want bool
	}{{old, false}, {next, true}, {next, false}} {
		if ok, err := st.AddMediumForLarge(ctx, e.ID, c.id, medium); err != nil || ok != c.want {
			t.Fatalf("backfill %d: %v %v", i, ok, err)
		}
	}
	refs(medium, 1)
	if err := st.ReplaceCoverRelations(ctx, e.ID, nil); err != nil {
		t.Fatal(err)
	}
	refs(old, 1)
	refs(next, 0)
	refs(medium, 0)
	if ok, err := st.AddMediumForLarge(ctx, e.ID, next, medium); err != nil || ok {
		t.Fatalf("removed cover restored: %v %v", ok, err)
	}
}

// 若其他角色也有人为重复，不能擅自删除视频；建索引失败时中图清理也要回滚。
func TestRepairIndexRollback(t *testing.T) {
	st := newEntriesStore(t)
	ctx := t.Context()
	uid, fid := mkUserAndFile(t, st, "rollback")
	if _, err := st.db.ExecContext(ctx, "DROP INDEX ux_relations_single"); err != nil {
		t.Fatal(err)
	}
	rels := []NewRelation{}
	for _, role := range []string{"video", "video", "cover_medium", "cover_medium"} {
		rels = append(rels, NewRelation{FileID: fid, Role: role, Source: "upload"})
	}
	if _, err := st.CreateEntry(ctx, Entry{ID: "rollback", Kind: "mv", OwnerID: uid, Title: "test", Status: "ready", Visibility: "global"}, rels); err != nil {
		t.Fatal(err)
	}
	if err := st.repairRelationIndexes(ctx); err == nil {
		t.Fatal("expected index creation failure")
	}
	e, err := st.GetEntry(ctx, "rollback")
	if err != nil || len(e.Relations) != 4 {
		t.Fatalf("lost relations: %d %v", len(e.Relations), err)
	}
	f, err := st.GetFile(ctx, fid)
	if err != nil || f.RefCount != 4 {
		t.Fatalf("refs=%d %v", f.RefCount, err)
	}
}
