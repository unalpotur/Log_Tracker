package api

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"
)

// Opt-in reproducible experiment. Never attach to an operator's database.
// Run with LOGSCOPE_ARCHIVE_ROWS=250000 go test ./internal/api -run '^TestArchiveLoad$' -count=1 -v
func TestArchiveLoad(t *testing.T) {
	if os.Getenv("LOGSCOPE_ARCHIVE_ROWS") == "" {
		t.Skip("set LOGSCOPE_ARCHIVE_ROWS")
	}
	n, err := strconv.Atoi(os.Getenv("LOGSCOPE_ARCHIVE_ROWS"))
	if err != nil || n < 50000 || n > 2000000 {
		t.Fatal("use 50000..2000000 rows")
	}
	path := filepath.Join(t.TempDir(), "bench.db")
	s, err := Open(path, "test-only", false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := t.Context()
	at := now()
	exec := func(query string, args ...any) {
		if _, err := s.db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO agents(name,token_hash) VALUES('fixture',randomblob(32));
 INSERT INTO sources(agent_id,kind,key,name,detail,state) VALUES(1,'service','app.service','app','','running');
 UPDATE archive_settings SET automatic=1,days=1;`)
	exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<?)
 INSERT INTO logs(source_id,uid,time,level,message)
 SELECT 1,'seed-'||i,?-(?-i)*?/?,
 CASE WHEN i%251=0 THEN 'error' ELSE 'info' END, printf('worker=%07d %0160d',i,i) FROM seq`, n, at, n, 2*day, n)
	exec("PRAGMA wal_checkpoint(TRUNCATE)")
	benchSize := func() int64 {
		var bytes int64
		for _, ext := range []string{"", "-wal"} {
			if st, e := os.Stat(path + ext); e == nil {
				bytes += st.Size()
			}
		}
		return bytes
	}
	read := func() time.Duration {
		t0 := time.Now()
		rows, err := s.readLogs(ctx, " AND x.time>=? AND x.time<? ORDER BY x.id DESC", []any{at - day, at + 1}, false)
		if err != nil || len(rows) != pageSize+1 || rows[0].ID != int64(n) {
			t.Fatal("invalid read", len(rows), err)
		}
		return time.Since(t0)
	}
	read()
	for phase := 0; phase < 2; phase++ {
		var reads, writes, clean []time.Duration
		before := benchSize()
		for i := 0; i < 9; i++ {
			ch := make(chan error, 1)
			if phase == 1 {
				go func() {
					t1 := time.Now()
					_, err := s.expiredBatch(ctx, at)
					clean = append(clean, time.Since(t1))
					ch <- err
				}()
				// Give the transaction a chance to acquire the single writer.
				time.Sleep(time.Millisecond)
			}
			start := time.Now()
			exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<100)
   INSERT INTO logs(source_id,uid,time,level,message) SELECT 1,?||i,?,'info','incoming' FROM seq`, fmt.Sprintf("new-%d-%d-", phase, i), at+2)
			writes = append(writes, time.Since(start))
			reads = append(reads, read())
			if phase == 1 {
				if err := <-ch; err != nil {
					t.Fatal(err)
				}

			}
		}
		for _, m := range [][]time.Duration{reads, writes, clean} {
			slices.Sort(m)
		}
		t.Logf("rows=%d cleanup=%t diskBefore=%d diskAfter=%d readMedian=%v insert100Median=%v insert100Max=%v", n, phase == 1, before, benchSize(), reads[4], writes[4], writes[8])
		if phase == 1 {
			t.Logf("cleanup median=%v", clean[4])
		}
	}
	var total, incoming int
	if err = s.db.QueryRowContext(context.Background(), "SELECT count(*),count(*) FILTER(WHERE time>?) FROM logs", at).Scan(&total, &incoming); err != nil || total != n-9*cleanupLimit+1800 || incoming != 1800 {
		t.Fatal(total, incoming, err)
	}
}

func TestRecentPageMatchesWholeArchive(t *testing.T) {
	s := start(t, filepath.Join(t.TempDir(), "archive.db")).s
	_, err := s.db.Exec(`INSERT INTO agents(name,token_hash) VALUES('a',randomblob(32)),('b',randomblob(32));
 INSERT INTO sources(agent_id,kind,key,name,detail,state) VALUES(1,'service','one.service','one','','running'),(2,'service','two.service','two','','running');
 WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<9000)
 INSERT INTO logs(source_id,uid,time,level,message) SELECT (i%2)+1,'e-'||i,1+(i*53)%9000,
 CASE WHEN i%41=0 THEN 'error' ELSE 'info' END, CASE WHEN i%71=0 THEN 'İşlem' ELSE 'other' END FROM seq;`)
	if err != nil {
		t.Fatal(err)
	}
	for _, cond := range []string{"", " AND x.id<4960", " AND x.id<3000", " AND x.time<100", " AND x.level='error'", " AND a.id=1 AND instr(log_fold(x.message),'işlem')>0", " AND x.id<2 AND a.id=1"} {
		q := " AND x.time>=?" + cond + " ORDER BY x.id DESC"
		args := []any{1}
		got, err := s.readLogs(t.Context(), q, args, false)
		if err != nil {
			t.Fatal(err)
		}
		want, err := queryLogs(t.Context(), s.readers, q, args, false, false, pageSize+1)
		if err != nil || len(got) != len(want) {
			t.Fatal(cond, len(got), len(want), err)
		}
		for i, row := range got {
			if row.ID != want[i].ID || row.Message != want[i].Message {
				t.Fatal("mismatch", cond, i, row.ID, want[i].ID)
			}
		}
	}
}
func TestCleanupRechecksPendingChunk(t *testing.T) {
	f := start(t, filepath.Join(t.TempDir(), "archive.db"))
	f.exec(`INSERT INTO agents(name,token_hash) VALUES('a',randomblob(32));
 INSERT INTO sources(agent_id,kind,key,name,detail,state) VALUES(1,'service','one.service','one','','running');
 INSERT INTO logs(source_id,uid,time,level,message) VALUES(1,'e',10,'info','protected');
 UPDATE archive_settings SET automatic=1,days=1,retention_version=4;`)
	p := retentionPolicy{Automatic: true, Days: 1, Version: 4}
	check := func(want bool) {
		t.Helper()
		changed, err := f.s.expireChunk(t.Context(), p, 20, day+20, []int64{1})
		if err != nil || changed != want {
			t.Fatal(changed, err)
		}
	}
	f.exec("UPDATE sources SET tracked=1,cursor=9")
	check(false)
	f.exec("UPDATE sources SET tracked=0")
	f.exec("UPDATE archive_settings SET retention_version=5")
	check(false)
	p.Version = 5
	check(true)
}
