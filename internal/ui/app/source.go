package app

import (
	"context"
	"strconv"

	"github.com/theduman/sqldiode/internal/config"
	"github.com/theduman/sqldiode/internal/query"
	"github.com/theduman/sqldiode/internal/readonly"
	"github.com/theduman/sqldiode/internal/schema"
)

// Source is everything the UI needs from a connection. The real
// implementation wraps readonly.DB; tests use a fake.
type Source interface {
	Conn() config.Connection
	ServerInfo() readonly.Info
	Databases(ctx context.Context) ([]string, error)
	Tables(ctx context.Context) ([]schema.Table, error)
	TableInfo(ctx context.Context, schemaName, table string) (*schema.TableInfo, error)
	Select(ctx context.Context, q query.Select) (*readonly.Result, error)
	Count(ctx context.Context, q query.Select) (int64, error)
	DDL(ctx context.Context, schemaName, table string) (string, error)
	Indexes(ctx context.Context, schemaName, table string) ([]schema.IndexDetail, error)
	Close() error
}

type Connector func(ctx context.Context, c config.Connection) (Source, error)

// MySQLConnector opens a real read-only connection. The password comes from
// the OS keyring unless the connection carries one (an unsaved form).
func MySQLConnector(ctx context.Context, c config.Connection) (Source, error) {
	pw := c.Password
	if pw == "" && !c.NoSavedPassword {
		var err error
		if pw, err = config.Password(c.Name); err != nil {
			return nil, err
		}
	}
	db, err := readonly.Open(ctx, c, pw)
	if err != nil {
		return nil, err
	}
	return &mysqlSource{db: db, loader: schema.NewLoader(db)}, nil
}

type mysqlSource struct {
	db     *readonly.DB
	loader *schema.Loader
}

func (s *mysqlSource) Conn() config.Connection   { return s.db.Conn }
func (s *mysqlSource) ServerInfo() readonly.Info { return s.db.Info }
func (s *mysqlSource) Close() error              { return s.db.Close() }

func (s *mysqlSource) Databases(ctx context.Context) ([]string, error) {
	return s.loader.Schemas(ctx)
}

func (s *mysqlSource) Tables(ctx context.Context) ([]schema.Table, error) {
	s.loader.Invalidate()
	return s.loader.Tables(ctx)
}

func (s *mysqlSource) TableInfo(ctx context.Context, sc, t string) (*schema.TableInfo, error) {
	return s.loader.Info(ctx, sc, t)
}

func (s *mysqlSource) Select(ctx context.Context, q query.Select) (*readonly.Result, error) {
	sql, err := q.SQL()
	if err != nil {
		return nil, err
	}
	return s.db.Query(ctx, sql)
}

func (s *mysqlSource) Count(ctx context.Context, q query.Select) (int64, error) {
	sql, err := q.CountSQL()
	if err != nil {
		return 0, err
	}
	res, err := s.db.Query(ctx, sql)
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(res.Rows[0][0].S, 10, 64)
}

func (s *mysqlSource) DDL(ctx context.Context, sc, t string) (string, error) {
	return s.loader.DDL(ctx, sc, t)
}

func (s *mysqlSource) Indexes(ctx context.Context, sc, t string) ([]schema.IndexDetail, error) {
	return s.loader.Indexes(ctx, sc, t)
}
