package store

import (
	"context"
	"testing"
)

// TestDeleteJobs 验证清除任务：排队中的可删，运行中的保留，返回未删除的 id。
func TestDeleteJobs(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()

	_, fileA := mkUserAndFile(t, st, "gc6")
	_, fileB := mkUserAndFile(t, st, "gc7")
	if err := st.EnqueueJob(ctx, "gc_file", "", fileA, map[string]string{"path": "a"}); err != nil {
		t.Fatalf("enqueue A: %v", err)
	}
	if err := st.EnqueueJob(ctx, "gc_file", "", fileB, map[string]string{"path": "b"}); err != nil {
		t.Fatalf("enqueue B: %v", err)
	}

	// 先领取一个任务，让它变成 running
	running, err := st.ClaimJob(ctx, []string{"gc_file"})
	if err != nil {
		t.Fatalf("claim: %v", err)
	}

	jobs, _, err := st.ListJobs(ctx, JobFilter{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	var queuedID string
	for _, j := range jobs {
		if j.ID != running.ID {
			queuedID = j.ID
		}
	}
	if queuedID == "" {
		t.Fatalf("没有找到排队中的任务: %+v", jobs)
	}

	deleted, skipped, err := st.DeleteJobs(ctx, []string{queuedID, running.ID, "not-exist"})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("应删除 1 个，实际 %d", deleted)
	}
	if len(skipped) != 2 {
		t.Fatalf("应跳过 2 个（运行中 + 不存在），实际 %v", skipped)
	}

	left, total, err := st.ListJobs(ctx, JobFilter{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total != 1 || len(left) != 1 || left[0].ID != running.ID {
		t.Fatalf("运行中的任务应保留: total=%d left=%+v", total, left)
	}
}
