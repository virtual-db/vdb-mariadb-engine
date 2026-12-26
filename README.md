# vdb-mariadb-engine

What is MariaDB's in VDB's storage. It builds `vdb-mysql-storage` with MariaDB's answers (session settings, `EXPLAIN`,
foreign-key error words, proven collations, pushdown conditions, foreign keys in DDL, long `UNIQUE` keys) and offers
storage to its product, `vdb-mariadb`, through one type. It imports only `vdb-mysql-storage`; the product imports
`vdb-core`.

## Use

```go
eng, err := engine.New(engine.Settings{Source: source, Release: release}, api) // api is a host.DriverAPI
err = eng.Connect(ctx)
eng.Serve(conn, connID) // one row connection from vdb.so
```

Managing `mariadbd`, accounts and the schema is in `vdb-mariadb`; logins and the plug-in socket are in
`vdb-mysql-daemon`.
