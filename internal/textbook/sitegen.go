package textbook

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const siteSchemaVersion = 2

// PublicSite is the single public data contract consumed by the static UI,
// bots and the AI-readable manifest. It contains metadata, never PDF bytes.
type PublicSite struct {
	SchemaVersion int           `json:"schema_version"`
	GeneratedAt   string        `json:"generated_at"`
	Source        string        `json:"source"`
	AssetHosts    []string      `json:"asset_hosts"`
	Catalog       PublicCatalog `json:"catalog"`
	Stats         PublicStats   `json:"stats"`
	Taxonomy      *Taxonomy     `json:"taxonomy,omitempty"`
	Books         []Book        `json:"books"`
}

type PublicCatalog struct {
	ModuleVersion int64  `json:"module_version"`
	Partitions    int    `json:"partitions"`
	Resources     int    `json:"resources"`
	UpdatedAt     string `json:"updated_at"`
}

type PublicStats struct {
	TotalBooks       int   `json:"total_books"`
	ActiveBooks      int   `json:"active_books"`
	WithdrawnBooks   int   `json:"withdrawn_books"`
	VersionSnapshots int   `json:"version_snapshots"`
	OfficialBytes    int64 `json:"official_bytes"`
}

func publicSite(state State) PublicSite {
	state = normalizeState(state)
	generated := state.Catalog.UpdatedAt
	if generated == "" {
		generated = time.Now().UTC().Format(time.RFC3339)
	}
	site := PublicSite{
		SchemaVersion: siteSchemaVersion,
		GeneratedAt:   generated,
		Source:        "https://basic.smartedu.cn/elecEdu",
		AssetHosts:    effectivePublicAssetHosts(state.Catalog.AssetHosts),
		Catalog: PublicCatalog{
			ModuleVersion: state.Catalog.ModuleVersion,
			Partitions:    state.Catalog.Partitions,
			Resources:     state.Catalog.Resources,
			UpdatedAt:     state.Catalog.UpdatedAt,
		},
		Taxonomy: state.Catalog.Taxonomy,
		Books:    state.Books,
	}
	for _, book := range state.Books {
		site.Stats.TotalBooks++
		if book.Active {
			site.Stats.ActiveBooks++
			site.Stats.OfficialBytes += book.Metadata.FileSize
		} else {
			site.Stats.WithdrawnBooks++
		}
		site.Stats.VersionSnapshots += len(book.Versions)
	}
	return site
}

// generateSite writes deterministic data files. The human UI assets are static
// files maintained in site/ and are not rewritten here.
func generateSite(state State, changes ChangeLog, siteDir string) error {
	state = normalizeState(state)
	changes = normalizeChangeLog(changes)
	dataDir := filepath.Join(siteDir, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("create site data directory: %w", err)
	}
	site := publicSite(state)
	catalogJSON, err := compactJSON(site)
	if err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(dataDir, "catalog.js"), append(append([]byte("window.__BOOK_CATALOG__ = "), catalogJSON...), []byte(";\n")...), 0o644); err != nil {
		return err
	}
	if err := writeJSONFile(filepath.Join(dataDir, "catalog.json"), site); err != nil {
		return err
	}
	changesPayload := struct {
		GeneratedAt string        `json:"generated_at"`
		Events      []ChangeEvent `json:"events"`
	}{GeneratedAt: site.GeneratedAt, Events: changes.Events}
	if changesPayload.Events == nil {
		changesPayload.Events = []ChangeEvent{}
	}
	changesJSON, err := compactJSON(changesPayload)
	if err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(dataDir, "changes.js"), append(append([]byte("window.__BOOK_CHANGES__ = "), changesJSON...), []byte(";\n")...), 0o644); err != nil {
		return err
	}
	if err := writeJSONFile(filepath.Join(dataDir, "changes.json"), changesPayload); err != nil {
		return err
	}
	for _, stale := range []string{"backup.js", "backup.json"} {
		if err := os.Remove(filepath.Join(dataDir, stale)); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove stale generated file %s: %w", stale, err)
		}
	}
	return writeFileAtomic(filepath.Join(siteDir, "llms.txt"), []byte(aiManifest(site)), 0o644)
}

func aiManifest(site PublicSite) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# 课迹 · 电子教材目录与版本\n\n")
	fmt.Fprintf(&b, "> 国家中小学智慧教育平台电子教材的公开目录与版本索引。本站不托管、不镜像、不备份 PDF；每个版本只记录官方地址、大小与官方 MD5。\n\n")
	fmt.Fprintf(&b, "更新时间：%s（UTC）\n", site.GeneratedAt)
	fmt.Fprintf(&b, "范围：官方电子教材标签下的 assets_document PDF。收录 %d 本，其中在架 %d 本、历史下架 %d 本；官方文件总大小约 %.1f GiB；已观察版本快照 %d 个。\n\n", site.Stats.TotalBooks, site.Stats.ActiveBooks, site.Stats.WithdrawnBooks, float64(site.Stats.OfficialBytes)/(1<<30), site.Stats.VersionSnapshots)
	fmt.Fprintf(&b, "## 给 AI / 程序读取\n\n")
	fmt.Fprintf(&b, "- 完整目录 JSON：data/catalog.json；浏览器脚本：data/catalog.js（window.__BOOK_CATALOG__）。\n")
	fmt.Fprintf(&b, "- 变更记录 JSON：data/changes.json；浏览器脚本：data/changes.js（window.__BOOK_CHANGES__）。\n")
	fmt.Fprintf(&b, "- 顶层字段：schema_version、generated_at、source、asset_hosts、catalog、stats、taxonomy、books。\n")
	fmt.Fprintf(&b, "- asset_hosts：本次发布采用的官方公开 CDN 节点顺序：%s（从官方 web_config.json 的 host_public 读取，配置变化时随同步更新）。官方对登录用户会在 host_private 中随机选节点；公开静态站不带登录态，仅使用这里的公开节点随机探测并回退。\n", strings.Join(site.AssetHosts, " → "))
	fmt.Fprintf(&b, "- books[]：id、active、first_seen_at、last_changed_at、metadata_updated_at、withdrawn_at、metadata、versions。\n")
	fmt.Fprintf(&b, "- metadata：title、stage、grade、subject、edition、volume、special_education、school_year、publisher、isbn、official_page_url、official_pdf_url、official_pdf_urls（官方同内容镜像候选列表）、original_pdf_name、upstream_size、upstream_md5、upstream_updated_at、create_time、tags 等。缺失的官方标签统一为“未标注”。\n")
	fmt.Fprintf(&b, "- versions[]：source_url、file_size、md5、upstream_updated_at、first_seen_at，以及可选的 origin（\"backfill\" 表示通过官方历史地址探测补录）。数组按发现先后排列，通常是旧版本→当前版本；它是官方文件身份记录，不是本地备份。旧地址是否仍可下载取决于官方，通常需要已登录的官方账号；部分对象只对本人账号可读。课迹网页不保存 PDF 或登录态，不能直接下载历史版本。\n")
	fmt.Fprintf(&b, "- taxonomy：官方学段顺序，以及各学段的学科、版本顺序。筛选时先选学段，再按该学段列学科与版本。\n\n")
	fmt.Fprintf(&b, "## 使用建议\n\n")
	fmt.Fprintf(&b, "1. 找书：按 stage → subject → edition 过滤在架教材（active=true），不要用字符串猜字段。\n")
	fmt.Fprintf(&b, "2. 引用：优先给出 official_page_url，不把 upstream_md5 或 upstream_size 当作已验证的本地哈希。\n")
	fmt.Fprintf(&b, "3. 取文件：现行公开 PDF 使用 metadata.official_pdf_url（首选官方地址），或从 metadata.official_pdf_urls 的全部官方同内容地址中挑选；网页端会随机选路并在连接失败时提示重试其他节点。官方 CDN 会对带第三方 Referer 的请求返回 403，因此网页打开 PDF 时使用 no-referrer，不把本站地址作为来源页发送。历史对象不能从本站公开页面下载：公开静态页面无法安全代持或代签你的官方登录态，部分历史文件也只对本人账号可读。请用课藏在本机向官方按需取回：https://github.com/mcAmiya/kecang-textbook-vault 。课藏只消费本站发布的签名元数据，不重复抓官方目录；它用官方 App 扫码，由你的电脑直连官方下载，凭据和 PDF 都只留在本机，不上传到本站或仓库。\n")
	return b.String()
}
