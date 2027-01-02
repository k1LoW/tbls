package postgres

import (
	"database/sql"

	"github.com/k1LoW/tbls/schema"
	"github.com/lib/pq"
)

func (p *Postgres) rowSecurity() (map[uint64]*schema.RowSecurity, error) {
	// PostgreSQL 9.5 does not have the permissive column. Its policies
	// are all permissive, so use that default when the key is absent.
	rows, err := p.db.Query(`
SELECT cls.oid, cls.relrowsecurity, cls.relforcerowsecurity,
       pol.policyname, COALESCE(to_jsonb(pol)->>'permissive', 'PERMISSIVE') = 'PERMISSIVE',
       pol.cmd, pol.roles, pol.qual, pol.with_check
FROM pg_catalog.pg_class AS cls
JOIN pg_catalog.pg_namespace AS ns ON ns.oid = cls.relnamespace
LEFT JOIN pg_catalog.pg_policies AS pol ON pol.schemaname = ns.nspname AND pol.tablename = cls.relname
WHERE cls.relkind IN ('r', 'p')
  AND ns.nspname NOT IN ('pg_catalog', 'information_schema')
  AND (cls.relrowsecurity OR cls.relforcerowsecurity OR pol.policyname IS NOT NULL)
ORDER BY cls.oid, pol.policyname
`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make(map[uint64]*schema.RowSecurity)
	for rows.Next() {
		var oid uint64
		var enabled, forced, permissive bool
		var name, command, using, withCheck sql.NullString
		var roles []string
		if err := rows.Scan(&oid, &enabled, &forced, &name, &permissive, &command, pq.Array(&roles), &using, &withCheck); err != nil {
			return nil, err
		}
		security := result[oid]
		if security == nil {
			security = &schema.RowSecurity{Enabled: enabled, Forced: forced}
			result[oid] = security
		}
		if name.Valid {
			security.Policies = append(security.Policies, &schema.Policy{
				Name: name.String, Permissive: permissive, Command: command.String,
				Roles: roles, Using: using.String, WithCheck: withCheck.String,
			})
		}
	}
	return result, rows.Err()
}
