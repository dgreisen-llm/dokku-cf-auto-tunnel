package cloudflare

import "encoding/json"

// decodeAccessAppListItem parses one Access app from a list-apps API result row.
func decodeAccessAppListItem(raw json.RawMessage) (AccessApp, error) {
	var row struct {
		ID       string            `json:"id"`
		Name     string            `json:"name"`
		Policies []json.RawMessage `json:"policies"`
	}
	if err := json.Unmarshal(raw, &row); err != nil {
		return AccessApp{}, err
	}
	app := AccessApp{ID: row.ID, Name: row.Name}
	for _, p := range row.Policies {
		var obj struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(p, &obj); err == nil && obj.ID != "" {
			app.PolicyIDs = append(app.PolicyIDs, obj.ID)
			continue
		}
		var id string
		if err := json.Unmarshal(p, &id); err == nil && id != "" {
			app.PolicyIDs = append(app.PolicyIDs, id)
		}
	}
	return app, nil
}
