package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "nvr.db"))
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestSeedAndLogin(t *testing.T) {
	st := newTestStore(t)
	if err := st.Seed("Secret123", true); err != nil {
		t.Fatalf("种子数据失败: %v", err)
	}

	u, err := st.Authenticate("admin", "Secret123", "127.0.0.1", 5, 10)
	if err != nil {
		t.Fatalf("正确密码登录失败: %v", err)
	}
	if u.Role != "管理员" {
		t.Fatalf("角色错误: %s", u.Role)
	}

	if _, err := st.Authenticate("admin", "wrong", "127.0.0.1", 5, 10); !errors.Is(err, ErrInvalidCredential) {
		t.Fatalf("错误密码应返回 ErrInvalidCredential，实际: %v", err)
	}

	token, err := st.CreateSession("admin", "127.0.0.1", "test", time.Hour)
	if err != nil || token == "" {
		t.Fatalf("创建会话失败: %v", err)
	}
	su, err := st.SessionUser(token)
	if err != nil || su.Name != "admin" {
		t.Fatalf("会话校验失败: %v", err)
	}
	st.DeleteSession(token)
	if _, err := st.SessionUser(token); err == nil {
		t.Fatal("删除后的会话不应通过校验")
	}
}

func TestLockout(t *testing.T) {
	st := newTestStore(t)
	if err := st.Seed("Secret123", false); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		_, _ = st.Authenticate("admin", "bad", "127.0.0.1", 5, 10)
	}
	if _, err := st.Authenticate("admin", "Secret123", "127.0.0.1", 5, 10); !errors.Is(err, ErrLocked) {
		t.Fatalf("连续失败后应锁定，实际: %v", err)
	}
}

func TestSegmentsAndAlarms(t *testing.T) {
	st := newTestStore(t)
	if err := st.Seed("Secret123", false); err != nil {
		t.Fatal(err)
	}
	day := "2026-12-07"
	seg := &Segment{
		Path: "/record/2026-12-07/CH01/080000.mp4", Ch: 1, Day: day,
		StartTs: dayStartUnix(day) + 8*3600, EndTs: dayStartUnix(day) + 8*3600 + 600,
		Kind: "cont", Size: 1024,
	}
	isNew, err := st.UpsertSegment(seg)
	if err != nil || !isNew {
		t.Fatalf("首次写入片段失败: new=%v err=%v", isNew, err)
	}
	if isNew, _ := st.UpsertSegment(seg); isNew {
		t.Fatal("重复写入不应新增")
	}
	list, err := st.ListSegments(1, day)
	if err != nil || len(list) != 1 {
		t.Fatalf("查询片段失败: %v len=%d", err, len(list))
	}
	if _, err := st.SegmentsBetween(1, seg.StartTs, seg.EndTs); err != nil {
		t.Fatalf("时间范围查询失败: %v", err)
	}

	a1, err := st.CreateAlarm("移动侦测", "大门口", 90, "", "")
	if err != nil {
		t.Fatal(err)
	}
	a2, _ := st.CreateAlarm("越界侦测", "装卸区", 80, "", "")
	if a1.ID == a2.ID {
		t.Fatalf("报警编号重复: %s", a1.ID)
	}
	if st.UnackedCount() != 2 {
		t.Fatalf("未确认报警数量错误: %d", st.UnackedCount())
	}
	if err := st.AckAlarm(a1.ID); err != nil {
		t.Fatal(err)
	}
	if st.UnackedCount() != 1 {
		t.Fatalf("确认后未读数错误: %d", st.UnackedCount())
	}
}

func TestExportQueue(t *testing.T) {
	st := newTestStore(t)
	if err := st.Seed("Secret123", false); err != nil {
		t.Fatal(err)
	}
	task, err := st.CreateExport(1, 1000, 2000, "mp4", true, "admin")
	if err != nil {
		t.Fatal(err)
	}
	next, err := st.NextQueuedExport()
	if err != nil || next == nil || next.ID != task.ID {
		t.Fatalf("导出队列读取失败: %v next=%v", err, next)
	}
	if err := st.UpdateExport(task.ID, "done", 100, "/export/x.mp4", 2048, ""); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetExport(task.ID)
	if err != nil || got.Status != "done" || got.Size != 2048 {
		t.Fatalf("导出状态更新失败: %+v err=%v", got, err)
	}
	if err := st.DeleteExport(task.ID); err != nil {
		t.Fatal(err)
	}
}

func TestRolePerms(t *testing.T) {
	st := newTestStore(t)
	if err := st.Seed("Secret123", false); err != nil {
		t.Fatal(err)
	}
	roles, err := st.ListRoles()
	if err != nil || len(roles) < 3 {
		t.Fatalf("内置角色缺失: %v len=%d", err, len(roles))
	}
	viewer, err := st.GetRole("普通查看员")
	if err != nil {
		t.Fatal(err)
	}
	if !viewer.Allowed("preview") || viewer.Allowed("users") {
		t.Fatal("普通查看员权限矩阵不正确")
	}
	if err := st.SetRolePerms("普通查看员", []int{1, 1, 1, 0, 0, 0, 0}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetRolePerms("普通查看员", []int{1}); err == nil {
		t.Fatal("权限矩阵长度错误应报错")
	}
}

func dayStartUnix(day string) int64 {
	t, _ := time.ParseInLocation("2006-01-02", day, time.Local)
	return t.Unix()
}