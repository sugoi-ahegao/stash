package manager

// fork: reads the snapshot of Stash's library that Falcon's search bar ranks
// (internal/falcon/match). Plain queries, because the repository would load
// every scene's relations one at a time.

import (
	"context"
	"fmt"
	"slices"

	"github.com/stashapp/stash/internal/falcon/match"
)

// falconRows runs a query and hands each row's columns to fn.
func (b falconBridge) falconRows(ctx context.Context, query string, fn func(row []interface{})) error {
	_, rows, err := b.manager.Database.QuerySQL(ctx, query, nil)
	if err != nil {
		return fmt.Errorf("reading the library: %w", err)
	}
	for _, row := range rows {
		fn(row)
	}
	return nil
}

func sqlInt(v interface{}) int {
	n, _ := v.(int64)
	return int(n)
}

func sqlText(v interface{}) string {
	switch s := v.(type) {
	case string:
		return s
	case []byte:
		return string(s)
	}
	return ""
}

func (b falconBridge) MatchLibrary(ctx context.Context) (*match.Library, error) {
	lib := &match.Library{}
	err := b.manager.Repository.WithReadTxn(ctx, func(ctx context.Context) error {
		studios, performers, scenes := map[int]int{}, map[int]int{}, map[int]int{}
		steps := []struct {
			query string
			row   func(r []interface{})
		}{
			{`SELECT id, name, COALESCE(parent_id, 0) FROM studios`, func(r []interface{}) {
				studios[sqlInt(r[0])] = len(lib.Studios)
				lib.Studios = append(lib.Studios, match.Studio{ID: sqlInt(r[0]), Name: sqlText(r[1]), ParentID: sqlInt(r[2])})
			}},
			{`SELECT studio_id, alias FROM studio_aliases`, func(r []interface{}) {
				if i, ok := studios[sqlInt(r[0])]; ok {
					lib.Studios[i].Aliases = append(lib.Studios[i].Aliases, sqlText(r[1]))
				}
			}},
			{`SELECT studio_id, url FROM studio_urls`, func(r []interface{}) {
				if i, ok := studios[sqlInt(r[0])]; ok {
					if d := match.HomeDomain(sqlText(r[1])); d != "" && !slices.Contains(lib.Studios[i].Aliases, d) {
						lib.Studios[i].Aliases = append(lib.Studios[i].Aliases, d)
					}
				}
			}},
			{`SELECT id, name FROM performers`, func(r []interface{}) {
				performers[sqlInt(r[0])] = len(lib.Performers)
				lib.Performers = append(lib.Performers, match.Performer{ID: sqlInt(r[0]), Name: sqlText(r[1])})
			}},
			{`SELECT performer_id, alias FROM performer_aliases`, func(r []interface{}) {
				if i, ok := performers[sqlInt(r[0])]; ok {
					lib.Performers[i].Aliases = append(lib.Performers[i].Aliases, sqlText(r[1]))
				}
			}},
			// CAST: the driver would otherwise hand a date column back as a time
			{`SELECT id, COALESCE(title, ''), COALESCE(code, ''), COALESCE(substr(CAST(date AS TEXT), 1, 10), ''),
				COALESCE(studio_id, 0) FROM scenes`, func(r []interface{}) {
				scenes[sqlInt(r[0])] = len(lib.Scenes)
				lib.Scenes = append(lib.Scenes, match.Scene{
					ID: sqlInt(r[0]), Title: sqlText(r[1]), Code: sqlText(r[2]), Date: sqlText(r[3]), StudioID: sqlInt(r[4]),
				})
			}},
			{`SELECT scene_id, performer_id FROM performers_scenes`, func(r []interface{}) {
				if i, ok := scenes[sqlInt(r[0])]; ok {
					lib.Scenes[i].PerformerIDs = append(lib.Scenes[i].PerformerIDs, sqlInt(r[1]))
				}
			}},
			// the shorter side is the resolution: a vertical 1080×1920 is 1080p
			{`SELECT sf.scene_id, f.basename, f.size, COALESCE(MIN(v.width, v.height), 0) FROM scenes_files sf
				JOIN files f ON f.id = sf.file_id LEFT JOIN video_files v ON v.file_id = f.id
				ORDER BY sf."primary" DESC`, func(r []interface{}) {
				if i, ok := scenes[sqlInt(r[0])]; ok {
					size, _ := r[2].(int64)
					lib.Scenes[i].Files = append(lib.Scenes[i].Files, match.File{Basename: sqlText(r[1]), Size: size, Height: sqlInt(r[3])})
				}
			}},
		}
		for _, s := range steps {
			if err := b.falconRows(ctx, s.query, s.row); err != nil {
				return err
			}
		}
		return nil
	})
	return lib, err
}
