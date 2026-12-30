package crmdb

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm/crmdb/sqlc"
)

// CheckColumns says which of the columns the service uses are missing or of another type. An
// installation switched off since an older version of the tables would otherwise take writes in the wrong place.
func CheckColumns(ctx context.Context, pool *pgxpool.Pool) error {
	tables := make([]string, 0, len(usedColumns))
	for _, used := range usedColumns {
		tables = append(tables, used.table)
	}
	found, err := sqlc.New(pool).ColumnTypes(ctx, tables)
	if err != nil {
		return fmt.Errorf("read the CRM database's columns: %w", err)
	}
	kinds := make(map[string]string, len(found))
	for _, column := range found {
		kinds[column.TableName+"."+column.ColumnName] = column.Kind
	}
	var wrong []string
	for _, used := range usedColumns {
		for column := range strings.FieldsSeq(used.columns) {
			name := used.table + "." + column
			switch kind := kinds[name]; kind {
			case used.kind:
			case "":
				wrong = append(wrong, name+" is missing")
			default:
				wrong = append(wrong, name+" is "+kind+", not "+used.kind)
			}
		}
	}
	if len(wrong) > 0 {
		return errors.New("the CRM database is not the one this version knows: " + strings.Join(wrong, "; "))
	}
	return nil
}
