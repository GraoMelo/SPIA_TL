package ingest

import (
	"path/filepath"
	"strings"

	"github.com/armorking/sepia/internal/evidence"
)

var queueByExt = map[string]evidence.Queue{
	".txt":      evidence.QueueHot,
	".md":       evidence.QueueHot,
	".markdown": evidence.QueueHot,
	".json":     evidence.QueueHot,
	".jsonl":    evidence.QueueHot,
	".csv":      evidence.QueueHot,
	".tsv":      evidence.QueueHot,
	".log":      evidence.QueueHot,
	".html":     evidence.QueueHot,
	".htm":      evidence.QueueHot,
	".eml":      evidence.QueueHot,
	".evtx":     evidence.QueueHot,
	".docx":     evidence.QueueStructural,
	".xlsx":     evidence.QueueStructural,
	".pptx":     evidence.QueueStructural,
	".pdf":      evidence.QueueStructural,
	".mbox":     evidence.QueueStructural,
	".odt":      evidence.QueueStructural,
	".ods":      evidence.QueueStructural,
	".odp":      evidence.QueueStructural,
	".doc":      evidence.QueueStructural,
	".xls":      evidence.QueueStructural,
	".ppt":      evidence.QueueStructural,
	".png":      evidence.QueueSlow,
	".jpg":      evidence.QueueSlow,
	".jpeg":     evidence.QueueSlow,
	".gif":      evidence.QueueSlow,
	".bmp":      evidence.QueueSlow,
	".tif":      evidence.QueueSlow,
	".tiff":     evidence.QueueSlow,
	".webp":     evidence.QueueSlow,
	".heic":     evidence.QueueSlow,
	".mp3":      evidence.QueueSlow,
	".wav":      evidence.QueueSlow,
	".flac":     evidence.QueueSlow,
	".ogg":      evidence.QueueSlow,
	".mp4":      evidence.QueueSlow,
	".avi":      evidence.QueueSlow,
	".mkv":      evidence.QueueSlow,
	".mov":      evidence.QueueSlow,
}

func RouteQueue(path string) evidence.Queue {
	ext := strings.ToLower(filepath.Ext(path))
	if q, ok := queueByExt[ext]; ok {
		return q
	}
	return evidence.QueueSlow
}

func sourceType(path string) string {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	if ext == "" {
		return "raw"
	}
	return ext
}
