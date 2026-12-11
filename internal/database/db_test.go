package database

import "testing"

func TestPrepareDSN(t *testing.T) {
	cases := []struct {
		in        string
		want      string
		txnPooler bool
	}{
		{
			"postgresql://postgres.ref:pw@aws-0-ap-southeast-1.pooler.supabase.com:6543/postgres",
			"postgresql://postgres.ref:pw@aws-0-ap-southeast-1.pooler.supabase.com:6543/postgres?sslmode=require",
			true,
		},
		{
			"postgresql://postgres.ref:pw@aws-0-ap-southeast-1.pooler.supabase.com:5432/postgres",
			"postgresql://postgres.ref:pw@aws-0-ap-southeast-1.pooler.supabase.com:5432/postgres?sslmode=require",
			false,
		},
		{
			"postgresql://postgres:pw@db.ref.supabase.co:5432/postgres?sslmode=verify-full&sslrootcert=/ca.crt",
			"postgresql://postgres:pw@db.ref.supabase.co:5432/postgres?sslmode=verify-full&sslrootcert=/ca.crt",
			false,
		},
		{
			"postgres://user:pw@localhost:5432/app",
			"postgres://user:pw@localhost:5432/app",
			false,
		},
		{
			"host=localhost user=u password=p dbname=app port=5432 sslmode=disable",
			"host=localhost user=u password=p dbname=app port=5432 sslmode=disable",
			false,
		},
	}
	for _, c := range cases {
		got, txn := prepareDSN(c.in)
		if got != c.want || txn != c.txnPooler {
			t.Errorf("prepareDSN(%q) = %q, %v; want %q, %v", c.in, got, txn, c.want, c.txnPooler)
		}
	}
}
