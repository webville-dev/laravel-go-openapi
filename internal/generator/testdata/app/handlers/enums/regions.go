package enums

import "fixture/models"

// AddRegion opens a region, so the regions aren't the same for every
// request.
func AddRegion(name string) {
	models.Regions = append(models.Regions, name)
}
