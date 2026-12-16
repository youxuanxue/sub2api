package repository

import (
	"context"
	"encoding/json"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// ListNewAPIPeerAccountsForCalibration loads lightweight NewAPI peer rows that
// hold calibrated Token Plan caps, avoiding full credentials/relations hydration.
func (r *accountRepository) ListNewAPIPeerAccountsForCalibration(ctx context.Context) ([]service.Account, error) {
	if r == nil || r.sql == nil {
		return nil, nil
	}
	const query = `
		SELECT
			id,
			platform,
			COALESCE(channel_type, 0),
			COALESCE(credentials->>'base_url', ''),
			(COALESCE(credentials->>'volc_ak', '') <> '' AND COALESCE(credentials->>'volc_sk', '') <> ''),
			COALESCE(extra, '{}'::jsonb)
		FROM accounts
		WHERE platform = $1
			AND deleted_at IS NULL
			AND (
				extra ? 'newapi_calibrated_5h_tokens'
				OR extra ? 'newapi_calibrated_7d_tokens'
				OR extra ? 'newapi_calibrated_monthly_tokens'
			)
	`
	rows, err := r.sql.QueryContext(ctx, query, service.PlatformNewAPI)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []service.Account
	for rows.Next() {
		var (
			id          int64
			platform    string
			channelType int
			baseURL     string
			hasVolcCP   bool
			extraBytes  []byte
		)
		if err := rows.Scan(&id, &platform, &channelType, &baseURL, &hasVolcCP, &extraBytes); err != nil {
			return nil, err
		}
		var extra map[string]any
		if len(extraBytes) > 0 {
			_ = json.Unmarshal(extraBytes, &extra)
		}
		creds := map[string]any{}
		if baseURL != "" {
			creds["base_url"] = baseURL
		}
		if hasVolcCP {
			creds[service.VolcAKCredentialKey] = "configured"
			creds[service.VolcSKCredentialKey] = "configured"
		}
		out = append(out, service.Account{
			ID:          id,
			Platform:    platform,
			ChannelType: channelType,
			Credentials: creds,
			Extra:       extra,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
