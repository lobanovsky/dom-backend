package store

import (
	"context"
	"math"

	"dom-backend/internal/model"
)

func (c *Calculator) AccrualReport(ctx context.Context, buildingID int64, from, to model.Date, serviceIDs []int64) (model.AccrualReport, error) {
	var result model.AccrualReport
	var organizationID int64
	if err := c.pool.QueryRow(ctx, `SELECT organization_id FROM buildings WHERE id=$1 AND deleted_at IS NULL`, buildingID).Scan(&organizationID); err != nil {
		return result, mapErr(err)
	}
	lines, err := collect[model.AccrualLine](c.pool.Query(ctx, `SELECT id AS service_id,name FROM services WHERE id=ANY($1) AND organization_id=$2 AND active AND deleted_at IS NULL ORDER BY name,id`, serviceIDs, organizationID))
	if err != nil {
		return result, err
	}
	if len(lines) != len(serviceIDs) {
		return result, invalid("Выберите действующие услуги организации дома")
	}
	result.Lines = lines
	positions := make(map[int64]int, len(lines))
	for i, line := range lines {
		positions[line.ServiceID] = i
	}
	for month, last := from.FirstOfMonth().Time, to.FirstOfMonth().Time; !month.After(last); month = month.AddDate(0, 1, 0) {
		// Обе части читаются одним запросом, чтобы одновременная фиксация не удвоила начисления.
		rows, e := c.pool.Query(ctx, `WITH saved AS (
 SELECT p.id,p.purpose,p.closed_at FROM billing_periods p WHERE p.month=$3 AND p.building_id=$1
 AND EXISTS(SELECT 1 FROM billing_calculations c WHERE c.period_id=p.id AND c.current_version)
 )
 SELECT 0::bigint,l.service_id,CASE WHEN c.status='ready' THEN l.cents END,s.closed_at IS NULL
 FROM saved s JOIN billing_calculations c ON c.period_id=s.id AND c.current_version
 JOIN billing_lines l ON l.calculation_id=c.id WHERE l.service_id=ANY($2)
 UNION ALL
 SELECT DISTINCT a.id,0::bigint,NULL::bigint,true FROM personal_accounts a
 JOIN premises p ON p.id=a.premises_id JOIN account_services x ON x.account_id=a.id
 WHERE p.building_id=$1 AND p.deleted_at IS NULL AND a.deleted_at IS NULL AND x.deleted_at IS NULL
 AND NOT EXISTS(SELECT 1 FROM saved WHERE purpose=a.purpose)
 AND a.opened_at<=$4 AND (a.closed_at IS NULL OR a.closed_at>=$3)
 AND x.service_id=ANY($2) AND x.valid_from <= $4 AND (x.valid_to IS NULL OR x.valid_to >= $3)`, buildingID, serviceIDs, month, month.AddDate(0, 1, -1))
		if e != nil {
			return result, e
		}
		var accounts []int64
		for rows.Next() {
			var account, service int64
			var cents *int64
			var preliminary bool
			if e = rows.Scan(&account, &service, &cents, &preliminary); e != nil {
				rows.Close()
				return result, e
			}
			result.Preliminary = result.Preliminary || preliminary
			if account != 0 {
				accounts = append(accounts, account)
				continue
			}
			line := &result.Lines[positions[service]]
			if cents == nil {
				line.Incomplete++
				result.Incomplete++
			} else {
				line.Cents += *cents
				result.Cents += *cents
			}
		}
		if e = rows.Err(); e != nil {
			return result, e
		}
		for _, id := range accounts {
			account, err := c.accountCalculation(ctx, id, model.Date{Time: month}, serviceIDs)
			if err != nil {
				return result, err
			}
			for _, line := range account.Lines {
				subtotal := &result.Lines[positions[line.ServiceID]]
				if line.Amount == nil {
					subtotal.Incomplete++
					result.Incomplete++
					continue
				}
				cents := int64(math.Round(*line.Amount * 100))
				subtotal.Cents += cents
				result.Cents += cents
			}
		}
	}
	return result, nil
}
