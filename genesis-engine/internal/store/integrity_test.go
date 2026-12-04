package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"testing"
)

func TestCheckSQLiteIntegrityChecksEveryResult(t *testing.T) {
	db := sql.OpenDB(integrityResultsConnector{results: []string{"ok", "row 7 missing from index"}})
	defer db.Close()

	err := checkSQLiteIntegrity(context.Background(), db)
	if !errors.Is(err, errCorruptDatabase) {
		t.Fatalf("checkSQLiteIntegrity() error = %v, want corruption error from later result row", err)
	}
}

type integrityResultsConnector struct {
	results []string
}

func (c integrityResultsConnector) Connect(context.Context) (driver.Conn, error) {
	return &integrityResultsConn{results: c.results}, nil
}

func (integrityResultsConnector) Driver() driver.Driver { return integrityResultsDriver{} }

type integrityResultsDriver struct{}

func (integrityResultsDriver) Open(string) (driver.Conn, error) {
	return &integrityResultsConn{}, nil
}

type integrityResultsConn struct {
	results []string
}

func (*integrityResultsConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("Prepare is not implemented")
}
func (*integrityResultsConn) Close() error { return nil }
func (*integrityResultsConn) Begin() (driver.Tx, error) {
	return nil, errors.New("Begin is not implemented")
}
func (c *integrityResultsConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return &integrityResultsRows{results: c.results}, nil
}

type integrityResultsRows struct {
	results []string
	index   int
}

func (*integrityResultsRows) Columns() []string { return []string{"integrity_check"} }
func (*integrityResultsRows) Close() error      { return nil }
func (r *integrityResultsRows) Next(dest []driver.Value) error {
	if r.index >= len(r.results) {
		return io.EOF
	}
	dest[0] = r.results[r.index]
	r.index++
	return nil
}
