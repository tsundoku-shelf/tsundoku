package requests

import (
	"time"

	"github.com/tsundoku-shelf/tsundoku/internal/metadata"
)

// PlanPreview is the volume plan of a series that is in no library yet.
func PlanPreview(p *metadata.SeriesPreview, today time.Time) VolumePlan {
	info := VolumeInfo{Total: p.Total, Finished: p.Status == metadata.StatusEnded, Checked: true}
	for _, v := range p.Volumes {
		info.Known = append(info.Known, KnownVolume{Number: v.Number, Date: v.Date})
	}
	return PlanVolumes(info, nil, nil, today)
}
