// discovery-eval 离线评估：曝光/点击/CTR/覆盖/Top refs。
// 用法：CATCUBE_DATABASE_URL=... go run ./cmd/discovery-eval -days 7 -out report.json
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type bucketStat struct {
	Bucket      int16   `json:"bucket"`
	Impressions int64   `json:"impressions"`
	Users       int64   `json:"users"`
	Refs        int64   `json:"refs"`
	Clicks      int64   `json:"clicks"`
	CTR         float64 `json:"ctr"`
}

type refStat struct {
	Ref    string `json:"ref"`
	Shown  int64  `json:"shown"`
	Clicks int64  `json:"clicks"`
}

type report struct {
	Days        int          `json:"days"`
	GeneratedAt string       `json:"generated_at"`
	Impressions int64        `json:"impressions"`
	UniqueUsers int64        `json:"unique_users"`
	UniqueRefs  int64        `json:"unique_refs"`
	Clicks      int64        `json:"clicks"`
	CTR         float64      `json:"ctr"`
	Buckets     []bucketStat `json:"buckets"`
	TopRefs     []refStat    `json:"top_refs"`
}

func main() {
	days := flag.Int("days", 7, "统计窗口天数")
	out := flag.String("out", "", "输出 JSON 文件（空=标准输出）")
	flag.Parse()
	dsn := os.Getenv("CATCUBE_DATABASE_URL")
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "缺少 CATCUBE_DATABASE_URL")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		fmt.Fprintln(os.Stderr, "连接失败:", err)
		os.Exit(1)
	}
	defer pool.Close()

	r := report{Days: *days, GeneratedAt: time.Now().UTC().Format(time.RFC3339), Buckets: []bucketStat{}, TopRefs: []refStat{}}
	if err := pool.QueryRow(ctx, `
		SELECT count(1), count(DISTINCT user_id), count(DISTINCT doc_ref)
		FROM dsc_exposure WHERE shown_at >= now() - ($1 || ' days')::interval`, *days).
		Scan(&r.Impressions, &r.UniqueUsers, &r.UniqueRefs); err != nil {
		fail(err)
	}
	if err := pool.QueryRow(ctx, `
		SELECT count(1) FROM dsc_click WHERE clicked_at >= now() - ($1 || ' days')::interval`, *days).
		Scan(&r.Clicks); err != nil {
		fail(err)
	}
	if r.Impressions > 0 {
		r.CTR = float64(r.Clicks) / float64(r.Impressions)
	}

	rows, err := pool.Query(ctx, `
		SELECT bucket, count(1), count(DISTINCT user_id), count(DISTINCT doc_ref)
		FROM dsc_exposure WHERE shown_at >= now() - ($1 || ' days')::interval
		GROUP BY bucket ORDER BY bucket`, *days)
	if err != nil {
		fail(err)
	}
	for rows.Next() {
		var b bucketStat
		if err := rows.Scan(&b.Bucket, &b.Impressions, &b.Users, &b.Refs); err != nil {
			fail(err)
		}
		r.Buckets = append(r.Buckets, b)
	}
	rows.Close()
	for i := range r.Buckets {
		_ = pool.QueryRow(ctx, `
			SELECT count(1) FROM dsc_click
			WHERE bucket=$1 AND clicked_at >= now() - ($2 || ' days')::interval`,
			r.Buckets[i].Bucket, *days).Scan(&r.Buckets[i].Clicks)
		if r.Buckets[i].Impressions > 0 {
			r.Buckets[i].CTR = float64(r.Buckets[i].Clicks) / float64(r.Buckets[i].Impressions)
		}
	}

	topRows, err := pool.Query(ctx, `
		SELECT e.doc_ref, count(1),
		       (SELECT count(1) FROM dsc_click c WHERE c.doc_ref=e.doc_ref
		          AND c.clicked_at >= now() - ($1 || ' days')::interval)
		FROM dsc_exposure e WHERE e.shown_at >= now() - ($1 || ' days')::interval
		GROUP BY e.doc_ref ORDER BY 2 DESC LIMIT 20`, *days)
	if err != nil {
		fail(err)
	}
	for topRows.Next() {
		var t refStat
		if err := topRows.Scan(&t.Ref, &t.Shown, &t.Clicks); err != nil {
			fail(err)
		}
		r.TopRefs = append(r.TopRefs, t)
	}
	topRows.Close()
	sort.SliceStable(r.TopRefs, func(i, j int) bool { return r.TopRefs[i].Shown > r.TopRefs[j].Shown })

	raw, _ := json.MarshalIndent(r, "", "  ")
	if *out == "" {
		fmt.Println(string(raw))
		return
	}
	if err := os.WriteFile(*out, raw, 0o644); err != nil {
		fail(err)
	}
	fmt.Println("wrote", *out)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "评估失败:", err)
	os.Exit(1)
}
