package db

import "database/sql"

// ConnStub exposes only what the read query builder needs.
type ConnStub struct {
	Conn *sql.DB
}

func (c *ConnStub) DB() *sql.DB {
	return c.Conn
}
