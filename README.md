# 课迹 · 电子教材公开目录

> 每一本教材，都有迹可循。课迹是面向 GitHub Pages 的公开目录与版本索引。

给国家中小学智慧教育平台的电子教材做一份长期、可查询的公开元数据目录。**仓库只保存很小的目录与版本记录，PDF 需要时回官方取。**

当前快照（2026-12-30）：目录共 3563 条资源，命中 **2586 本**电子教材，当前版本的官方标注大小合计约 **195.3 GiB**。全量历史对象探测后，1706 本教材另有 3184 个仍可访问的旧官方对象，共记录 **5770 个版本快照**（含当前版本）。仓库里没有任何 PDF。

这是一个独立仓库，只包含静态站和更新它所需的元数据同步引擎。界面按官方学段、学科、版本浏览，支持搜索、查看版本详情、打开当前公开 PDF 和查看版本变更记录；不登录、不读取凭据、不提供历史版本下载。需要扫码登录并按需取回历史 PDF 的是另一个独立项目，不属于本仓库。

## 快速开始

需要 Go **1.23 或更高版本**（以 `go.mod` 为准），不需要 Node/npm/CGO。

```bash
go test ./... -count=1
go vet ./...

# 首次克隆后生成站点数据（只读公开元数据，不登录、不下载 PDF）
go run ./cmd/textbook-sync sync

# 本地预览
python3 -m http.server 8766 --directory site
# 打开 http://127.0.0.1:8766/
```

已提交的 `state/catalog.json` 是权威快照。`site/data/*` 和 `site/llms.txt` 是由它生成的公开数据，不提交到 Git，但会进入 Pages 部署产物。手写的 `site/index.html`、`site/assets/` 和 `site/README.md` 始终在仓库中。

## 仓库结构

```text
site/                            静态站：目录、版本记录、数据说明和前端资源
cmd/textbook-sync/               命令行：sync / backfill / login / download
internal/textbook/               元数据同步、历史补录、规范化、官方标签树、状态与静态站生成
internal/smartedu/               官方登录、网关签名、对象头探测、按需 PDF 下载
state/catalog.json               权威元数据状态（schema_version 3）
state/changes.json               持久化变更事件（schema_version 2）
config.json                      官方目录地址与收录筛选
.github/workflows/sync.yml       每 6 小时同步公开元数据并部署 Pages
site/README.md                   页面功能与使用说明
```

## 元数据怎么更新

```text
官方目录版本 / 分区 / 教材详情 / 官方标签树
                      │
                      ▼
筛选「电子教材」+ assets_document → 规范化书目 + 官方标签分类顺序
                      │
                      ▼
           逐个比对官方文件身份快照
              ├─ 新书 / 新版本 / 下架 / 恢复 / 元数据变化 → 写事件
              └─ 没有变化 → 只刷新核对时间
                      │
                      ▼
state/catalog.json + state/changes.json → site/data/* + site/llms.txt
```

### 收录范围和分类

`config.json` 选中官方标签 `ac92c18a-58c8-41da-86a5-f44afe3a90f7`（**电子教材**），资源类型为 `assets_document`。当前目录 3563 条里，命中电子教材标签的有 2909 条，其中 2586 条是有 PDF 的 `assets_document`；另外 323 条 `thematic_course` 和 654 条不带该标签的文档不收录。最初给出的默认筛选链接只是「高中 / 语文 / 统编版」的视图，不是全部目录。

分类名称和顺序来自官方标签树：学段为小学、初中、小学（五•四学制）、初中（五•四学制）、高中、特殊教育；先选学段，再选该学段的学科与版本。官方缺失的字段写「未标注」，不靠书名猜。

### 什么算「更新」

同步器为每本书保存 `versions[]`。版本身份由详情接口里的 PDF 地址、文件大小、官方 MD5、上游更新时间等共同描述；地址变化或官方标注的任一文件标识变化都会追加新快照，旧快照保留。只改标题、封面、标签等展示字段会记 `metadata_changed`，不产生文件版本。

- 官方悄悄替换文件却沿用全部旧标识时，仅靠元数据比对发现不了；因此站点的 MD5 是**官方元数据**，不是本站验证过的内容哈希。
- 详情临时失败会保留旧书目并写入失败列表；只有书目从本次筛选结果消失才标记下架。若匹配到 0 本，程序直接失败，不会清空历史。
- 下架只改状态，不删历史。

### 历史快照补录

日常同步只看当前详情，不需要登录。历史对象由单独的 `backfill` 在本机补录；它使用已保存的官方登录态，对历史地址发 `GET` + `Range: bytes=0-0`，只读取对象大小、ETag/MD5 和对象时间，不下载正文。

- `assets_document/<资源ID>.pkg/pdf.pdf`：最老一代旧对象；部分需要登录。
- `assets/<资源ID>.pkg/pdf.pdf`：上一代通用旧对象；和当前地址相同则跳过。
- 探测结果前置到 `versions[]`（保持旧→新），标 `origin: "backfill"`，写 `version_backfilled` 事件；`md5` 取对象 ETag，只接受合法 MD5 形式。
- 幂等：按“地址 + 大小 + MD5”去重；401 会中止并保留已完成进度。只写状态、事件、生成的站点数据和 `.sync/backfill.json` 报告，不进入 Actions；不会把凭据或 PDF 写入仓库。

## 在 GitHub 上启用 Pages

1. 在 GitHub 新建空仓库，把本仓库推送到 `main` 分支。
2. **Settings → Pages → Build and deployment → Source** 选择 **GitHub Actions**。
3. **Settings → Actions → General → Workflow permissions** 选择 **Read and write permissions**。
4. **Actions → Sync textbook metadata → Run workflow** 手动运行一次。之后在 UTC 00:17 / 06:17 / 12:17 / 18:17（北京时间 08:17 / 14:17 / 20:17 / 次日 02:17）自动运行。

工作流安装 Go → `go test ./... -count=1` → 编译 `cmd/textbook-sync` → 只运行 `textbook-sync sync` → 有变化才提交 `state/catalog.json` 与 `state/changes.json` → 保存同步报告 artifact → 部署 `site/` 到 Pages。不使用 Release，不跑 PDF 下载，不需要任何 Secret 或官方登录态。

## 命令行（维护与进阶）

维护命令都在仓库根目录运行。官方登录流程依据官网前端行为实现，并非稳定公开 API；请只在正常限速下使用，遵守平台条款及当地法律。

```bash
# 刷新元数据、变更记录和站点数据（不需要登录，不下载 PDF）
go run ./cmd/textbook-sync sync

# 终端扫码，凭据只写本机用户配置目录（权限 0600）
go run ./cmd/textbook-sync login

# 探测并补录历史版本；建议先小规模预检
go run ./cmd/textbook-sync backfill -limit 5 -workers 4
go run ./cmd/textbook-sync backfill
```

`sync` 参数：`-config config.json`、`-state state/catalog.json`、`-changes state/changes.json`、`-site site`、`-report .sync/report.json`。
`backfill` 参数：`-state` / `-changes` / `-site` / `-report`，`-token`，`-workers`（默认 4，上限 16），`-limit`（默认 0 全量）。`login` 支持 `-timeout` 与 `-token`。凭据默认在 macOS 的 `~/Library/Application Support/textbook-sync/token.json`，Linux 的 `~/.config/textbook-sync/token.json`；不要提交或分享。CLI 也保留了 `download` 维护子命令，但 Pages 页面和 Actions 都不调用它。

`config.json` 当前的筛选与抓取规则：

```json
{
  "catalog_version_url": "https://s-file-1.ykt.cbern.com.cn/zxx/ndrs/resources/tch_material/version/data_version.json",
  "detail_url_template": "https://s-file-1.ykt.cbern.com.cn/zxx/ndrv2/resources/tch_material/details/{id}.json",
  "page_url_template": "https://basic.smartedu.cn/tchMaterial/detail?contentType=assets_document&contentId={id}&catalogType=tchMaterial&subCatalog=tchMaterial",
  "tag_tree_url": "https://s-file-2.ykt.cbern.com.cn/zxx/ndrs/tags/tch_material_tag.json",
  "selection": {
    "tag_ids": ["ac92c18a-58c8-41da-86a5-f44afe3a90f7"],
    "resource_types": ["assets_document"]
  },
  "workers": 12
}
```

`tag_ids` 必须全部命中（AND）；`resource_types` 至少命中其一；留空或格式错误会直接报错。`tag_tree_url` / `workers` 可省略（分别表示不用官方展示顺序、默认并发 12）。改筛选范围会让不匹配的旧书变成下架，历史保留；要换完全不同的书目请用独立仓库或干净状态。

## 数据格式

公开 `schema_version` 为 2；内部状态每本书带 `metadata` 和 `versions[]`，版本字段为 `source_url`、`file_size`、`md5`、`upstream_updated_at`、`first_seen_at`，以及可选 `origin`（`backfill` 表示历史探测补录）。页面按当前版本优先展示，编号仍对应 `versions[]` 从旧到新。事件类型：`book_added`、`version_added`、`version_backfilled`、`metadata_changed`、`withdrawn`、`restored`；没有 PDF 备份事件。

测试覆盖：`internal/textbook` 覆盖同步、筛选、官方标签树、失败与下架、历史前置顺序、补录幂等和登录过期保留状态；`internal/smartedu` 覆盖设备标识、票据、扫码确认、字段解密、时钟偏移和签名，以及公开/签名/旧地址下载、Range 探测、权限和凭据不泄漏。静态页在桌面与手机宽度均做过真实浏览器验证。

## 限制与版权

- 上游目录、详情、标签树和登录网关不是稳定公开 API，可能改版、限流或关闭。失败时保留已有状态并记录原因。
- 元数据中的 MD5/大小是官方声明，可能与实际文件不一致；旧版本也不保证仍能取回。需要可靠内容归档时应在本地另行保存并校验真实文件。
- GitHub Actions、Pages 和仓库配额可能调整。2586 本 PDF 约 195 GiB，本项目刻意不把它们放进 GitHub、Release 或 Pages。
- 教材版权归原出版机构和平台所有。本项目只提供元数据索引和官方入口的便捷访问，不代表官方认可或合作。使用、下载和分享时请遵守平台条款及所在地法律。

提交遵循 Conventional Commits；自动同步提交使用 `chore(catalog): refresh textbook metadata`。
