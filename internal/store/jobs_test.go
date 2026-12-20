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

	deleted, skipped, err := st.DeleteJobs(ctx, []string{queuedID, running.ID, "not-exist"}, false)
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

	// includeRunning=true 时可以删掉运行中的任务
	deleted, skipped, err = st.DeleteJobs(ctx, []string{running.ID}, true)
	if err != nil {
		t.Fatalf("delete running: %v", err)
	}
	if deleted != 1 || len(skipped) != 0 {
		t.Fatalf("includeRunning 应删除运行中任务: deleted=%d skipped=%v", deleted, skipped)
	}
}

// TestClearFinishedJobsAndRequeue 验证：清除已完成/失败任务；启动时把遗留的 running 重新排队。
func TestClearFinishedJobsAndRequeue(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()

	_, fileA := mkUserAndFile(t, st, "gc8")
	_, fileB := mkUserAndFile(t, st, "gc9")
	_, fileC := mkUserAndFile(t, st, "gc10")
	if err := st.EnqueueJob(ctx, "gc_file", "", fileA, map[string]string{"path": "a"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if err := st.EnqueueJob(ctx, "gc_file", "", fileB, map[string]string{"path": "b"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if err := st.EnqueueJob(ctx, "gc_file", "", fileC, map[string]string{"path": "c"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	jobs, _, err := st.ListJobs(ctx, JobFilter{Page: 1, PageSize: 20})
	if err != nil || len(jobs) != 3 {
		t.Fatalf("list: %v %+v", err, jobs)
	}
	if err := st.FinishJob(ctx, jobs[0].ID, "succeeded", ""); err != nil {
		t.Fatalf("finish succeeded: %v", err)
	}
	if err := st.FinishJob(ctx, jobs[1].ID, "failed", "boom"); err != nil {
		t.Fatalf("finish failed: %v", err)
	}
	// 第三个保持 queued；再抢占它变成 running，模拟进程崩溃时遗留
	if _, err := st.ClaimJob(ctx, []string{"gc_file"}); err != nil {
		t.Fatalf("claim: %v", err)
	}

	deleted, err := st.DeleteFinishedJobs(ctx, false)
	if err != nil {
		t.Fatalf("clear finished: %v", err)
	}
	if deleted != 2 {
		t.Fatalf("应清除 2 个已完成/失败任务，实际 %d", deleted)
	}
	_, total, err := st.ListJobs(ctx, JobFilter{Page: 1, PageSize: 20})
	if err != nil || total != 1 {
		t.Fatalf("运行中的任务应保留: total=%d err=%v", total, err)
	}

	// includeRunning=true 连运行中的一起清
	if _, err := st.DeleteFinishedJobs(ctx, true); err != nil {
		t.Fatalf("clear finished include running: %v", err)
	}
	_, total, _ = st.ListJobs(ctx, JobFilter{Page: 1, PageSize: 20})
	if total != 0 {
		t.Fatalf("应全部清除，剩余 %d", total)
	}
}

// TestDeleteAllJobs 验证清空队列：未勾选「同时清除运行中的任务」时保留 running。
func TestDeleteAllJobs(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()

	_, fileA := mkUserAndFile(t, st, "gc11")
	_, fileB := mkUserAndFile(t, st, "gc12")
	_, fileC := mkUserAndFile(t, st, "gc13")
	for i, f := range []string{fileA, fileB, fileC} {
		if err := st.EnqueueJob(ctx, "gc_file", "", f, map[string]string{"path": string(rune('a' + i))}); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
	}
	// 抢占一条变成 running，另一条标记 succeeded
	running, err := st.ClaimJob(ctx, []string{"gc_file"})
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	jobs, _, err := st.ListJobs(ctx, JobFilter{Page: 1, PageSize: 50})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, j := range jobs {
		if j.ID != running.ID {
			if err := st.FinishJob(ctx, j.ID, "succeeded", ""); err != nil {
				t.Fatalf("finish: %v", err)
			}
		}
	}

	// 不含 running：只删掉其余两条
	deleted, err := st.DeleteAllJobs(ctx, false)
	if err != nil {
		t.Fatalf("delete all: %v", err)
	}
	if deleted != 2 {
		t.Fatalf("应删除 2 条（非运行中），实际 %d", deleted)
	}
	left, total, err := st.ListJobs(ctx, JobFilter{Page: 1, PageSize: 50})
	if err != nil || total != 1 || len(left) != 1 || left[0].ID != running.ID {
		t.Fatalf("运行中的任务应保留: total=%d err=%v left=%+v", total, err, left)
	}

	// 含 running：全部清空
	deleted, err = st.DeleteAllJobs(ctx, true)
	if err != nil {
		t.Fatalf("delete all include running: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("应删除运行中的 1 条，实际 %d", deleted)
	}
	if _, total, _ := st.ListJobs(ctx, JobFilter{Page: 1, PageSize: 50}); total != 0 {
		t.Fatalf("应全部清空，剩余 %d", total)
	}
}
