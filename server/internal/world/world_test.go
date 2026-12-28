package world

import (
	"testing"
	"time"
)

const seed = `create table t(id integer primary key, a int);
with recursive g(i) as (select 1 union all select i+1 from g where i<5000) insert into t select i, i%7 from g;`

func TestForkIsIndependent(t *testing.T) {
	w, err := New(seed)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	start := time.Now()
	f, err := w.Fork()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	t.Logf("fork took %s", time.Since(start))
	n, err := f.Exec("delete from t where a=1")
	if err != nil || n == 0 {
		t.Fatalf("delete: %d %v", n, err)
	}
	// Growing a forked database must work too.
	if _, err := f.Exec("insert into t(a) select a from t union all select a from t"); err != nil {
		t.Fatal(err)
	}
	if v, _ := w.Number("select count(*) from t"); v != 5000 {
		t.Fatalf("original changed: %v", v)
	}
	g, err := f.Fork()
	if err != nil {
		t.Fatal(err)
	}
	g.Close()
}

func TestGuards(t *testing.T) {
	w, _ := New(seed)
	defer w.Close()
	for _, q := range []string{
		"delete from t", "select 1; delete from t", "pragma query_only=off",
		"attach database 'x.db' as x", "/* hi */ drop table t", "with x as (select 1) delete from t",
	} {
		if _, err := w.Query(q, 5); err == nil {
			t.Errorf("read path accepted %q", q)
		}
	}
	for _, q := range []string{"vacuum into 'x.db'", "attach 'x' as y", "delete from t; attach 'x' as y", "select 1", ""} {
		if _, err := w.Exec(q); err == nil {
			t.Errorf("write path accepted %q", q)
		}
	}
	if _, err := w.ExecTrusted("attach database 'x.db' as x"); err == nil {
		t.Error("attach limit is not enforced")
	}
	if v, _ := w.Number("select count(*) from t"); v != 5000 {
		t.Fatalf("data changed: %v", v)
	}
	start := time.Now()
	if _, err := w.Query("with recursive g(i) as (select 1 union all select i+1 from g) select count(*) from g", 5); err == nil {
		t.Error("runaway query was not stopped")
	}
	if d := time.Since(start); d > 6*time.Second {
		t.Errorf("runaway query ran %s", d)
	}
	if _, err := w.Query("select count(*) from t", 5); err != nil {
		t.Errorf("world unusable after a stopped query: %v", err)
	}
}
