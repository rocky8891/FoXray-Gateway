package gateway

import (
	"errors"
	"strings"
)

func warpDataCenter(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	value := warpColo(raw)
	if value == "" {
		return "", errors.New("数据中心须为三位英文字母")
	}
	return value, nil
}

// Input is already sorted by eligibility and raw quality. Do not give a
// geography bonus to the numerical score used for official verification.
func orderWarpChoices(rows []any, policy M) {
	preferred := warpColo(str(policy["preferred_colo"]))
	for len(rows) > 0 {
		end := 1
		for end < len(rows) && yes(obj(rows[end])["eligible"]) == yes(obj(rows[0])["eligible"]) {
			end++
		}
		seen := map[string]bool{}
		for i := 0; i < min(end, 3); i++ {
			best := i
			threshold := num(obj(rows[i])["quality_score"]) - 3
			priority := func(row M) int {
				c := warpColo(str(row["colo"]))
				if c == "" {
					return 0
				}
				p := 0
				if i > 0 && !seen[c] {
					p = 2
				}
				if c == preferred {
					p++
				}
				return p
			}
			for j := i + 1; j < end; j++ {
				r := obj(rows[j])
				if num(r["quality_score"]) < threshold {
					break
				}
				if priority(r) > priority(obj(rows[best])) {
					best = j
				}
			}
			pick := rows[best]
			copy(rows[i+1:best+1], rows[i:best])
			rows[i] = pick
			seen[warpColo(str(obj(pick)["colo"]))] = true
		}
		rows = rows[end:]
	}
}
