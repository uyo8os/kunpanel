package websites

import "fmt"

// SiteDatabase references a database provisioned for this site. Credentials
// are kept in the database manager's encrypted connection store.
type SiteDatabase struct {
	Instance string `json:"instance"`
	Name     string `json:"name"`
}

func SetSiteDatabase(id string, database SiteDatabase) error {
	mu.Lock()
	defer mu.Unlock()
	load()
	for i, site := range list {
		if site.ID != id {
			continue
		}
		if site.Database != nil && *site.Database == database {
			return nil
		}
		list[i].Database = &database
		if err := save(); err != nil {
			list[i] = site
			return err
		}
		return nil
	}
	return fmt.Errorf("站点不存在")
}
