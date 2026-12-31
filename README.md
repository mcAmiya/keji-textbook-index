# 课迹 Keji · 中小学电子课本目录

**2,586 本现行电子教材，5,770 条版本记录，打开网页就能查。**

课迹把国家中小学智慧教育平台公开目录中的中小学电子教材，整理成一本可搜索、可筛选的在线目录。覆盖小学、初中、高中与特殊教育，按官方学段、学科、版本分类，能搜书名、出版社、ISBN 与学科。**不用安装、不用登录、不用扫码**，现行公开的 PDF 点开就能看。

[![在线浏览课迹](https://img.shields.io/badge/在线浏览-2%2C586_本电子课本-1f6e5a?style=for-the-badge)](https://mcAmiya.github.io/keji-textbook-index/) [![下载课藏取回历史版本](https://img.shields.io/badge/本地取回-课藏-b56a2c?style=for-the-badge)](https://github.com/mcAmiya/kecang-textbook-vault/releases/latest)

![课迹在线目录：按学段、学科、版本查找中小学电子课本](docs/screenshots/keji-catalog.png)

## 为什么值得收藏

- **找书不用再翻平台**：学段、年级、学科、版本和册次都能筛，书名、出版社、ISBN 也能直接搜；官方标了什么就展示什么，信息不全就写“未标注”，不猜、不编。
- **现行公开 PDF 直接打开**：不用注册、下载客户端或关注公众号，点“打开公开 PDF”会按官方配置的公开节点列表随机选起点；当前节点网络不可达会自动换下一个，全部失败才提示当前网络无法连接官方 PDF。
- **版本变化有迹可循**：谁在什么时候新增、换文件、改元数据或下架，都在[版本记录](https://mcAmiya.github.io/keji-textbook-index/#changes)里；每本书保留完整的官方版本快照。
- **历史版本也有办法**：公开网页只能直接打开现行公开 PDF，旧版本通常需要官方登录态。把[课藏](https://github.com/mcAmiya/kecang-textbook-vault/releases/latest)下载到电脑，用官方「智慧中小学」App 扫码，就能在本机把现行版和历史版直接取回；凭据和 PDF 只留在本机。

> 课迹是非官方的公益索引项目，只保存公开元数据与版本线索，不搬运、不托管任何 PDF。教材内容与文件的版权归原权利人所有。

## 课迹和课藏是什么关系

一句话：**课迹负责“找书”，课藏负责“把书拿回电脑”。**

- **课迹（本仓库）**：纯静态的公开目录，打开网页就能用；现行公开 PDF 直接打开，不接触你的官方账号。
- **[课藏](https://github.com/mcAmiya/kecang-textbook-vault)**：课迹的本地取回搭档。读取课迹发布的签名目录，用官方 App 扫码后向官方取回公开版或历史版，支持 Windows、macOS、Linux；发现新版可一键下载、校验并替换重启，失败保留旧版本。

## 项目怎么组成

课迹从一个纯元数据采集器和一个独立分支上的可视化网页组成：

- **`main` 分支（本分支）**：只抓取、规范化、比对官方公开元数据，保存版本快照与变更日志。没有登录、没有凭据、没有 PDF 下载或代理。
- **`gh-pages` 分支**：只放可视化的静态网页模板和**已编译好的目录数据**。页面不需要运行 Go，GitHub Pages 直接从该分支提供访问。需要在本机扫码登录、按需取回 PDF 的是另一个独立仓库[「课藏」](https://github.com/mcAmiya/kecang-textbook-vault)，不属于本仓库。

目录与版本记录非常小，所有 PDF 都留在官方。当前快照：3563 条目录中命中 **2586 本**电子教材，**5770 个版本快照**（含历史补录的 3184 个旧版本）；当前版本官方标注总大小约 **195.3 GiB**，仓库内没有任何 PDF。

## 本地运行与开发

公开目录与网页：<https://mcAmiya.github.io/keji-textbook-index/>。页面可以直接使用，不需要登录；公开 PDF 会从官方地址在新窗口打开，请按浏览器提示保存。

**官方文件节点说明：** 官方的节点选择不是写死的。官方配置 `https://grey-config.ykt.cbern.com.cn/web_config.json` 提供 `host_public`、`host_private` 等节点列表：公开资源使用 `host_public`，登录态资源使用 `host_private`，官方网页会从对应列表里随机取一个节点。课迹每次同步读取这份官方配置，把公开节点顺序写入 `asset_hosts` 并随目录发布，目录里的候选地址按官方公开顺序展开；封面等规范地址也跟随官方公开列表的第一节点。配置临时获取失败时沿用上次成功值，首次没有历史值时用 r1 / r2 / r3 的官方编号顺序兜底。目录版本身份、大小与 MD5 不因节点轮换而改变。

课迹网页打开公开 PDF 前会从官方公开节点里随机选一个起点做可达性预检，网络失败、超时或节点不可用时换下一个，全部不可达才提示用户，不会弹出空白页。课藏复用同一份候选列表，并按顺序检测回退；公开节点都不可用或要求登录时，才使用本机用户自己的官方登录态访问对应的官方私有节点，不把 r1 或 r2 固定成唯一入口。

**网页预检的边界：** 课迹是纯静态网页，跨域 `no-cors` 预检只能判断节点在网络层是否可达，不能读取官方返回的 HTTP 状态码。若节点可达但官方对文件返回 403 或要求登录，浏览器可能跳到该官方地址并由官方页面给出最终提示；网页不会伪造文件或绕过官方鉴权。节点本身也可能限流或调整为仅账号可读，所有失败都会在页面给出清晰提示。

官方 CDN 还会对带有第三方 `Referer` 的 PDF 请求返回 403，而手动粘贴地址时浏览器不发送 `Referer`，所以看起来“复制链接就能打开”。课迹页面和跳转前的占位页都声明 `no-referrer`，官方外链也带 `noreferrer`，打开公开 PDF 时不会把课迹或 GitHub Pages 的地址作为来源页发给官方节点。

**为什么历史版本不能在网页直接下载：** 课迹是公开静态站点，只保存官方目录与版本元数据，不存储 PDF，也不接收、代持或转发任何人的官方登录态。历史版本通常需要已登录官方账号，部分文件只对本人账号可读，公开网页无法替用户向官方签署下载请求。需要历史版本时，请把[课藏](https://github.com/mcAmiya/kecang-textbook-vault)下载到自己的电脑，用官方「智慧中小学」App 扫码后由课藏直接向官方取回；凭据与 PDF 只留在本机，不经过课迹的仓库或服务器。课藏只消费课迹发布的签名元数据，不重复抓取官方目录，也不会上传 PDF 或凭据。

需要 Go **1.23 或更高版本**（以 `go.mod` 为准），不需要 Node、npm 或 CGO。

```bash
go test ./... -count=1
go vet ./...

# 只刷新 state/catalog.json 与 state/changes.json；不编译网页、不登录、不下载 PDF
go run ./cmd/textbook-sync sync
```

网页源码在 `gh-pages` 分支。要在本地预览：

```bash
git worktree add ../keji-site gh-pages
python3 -m http.server 8766 --directory ../keji-site
# 打开 http://127.0.0.1:8766/
```

如果要重新生成页面数据到单独目录：

```bash
go run ./cmd/textbook-sync build -site ../keji-site -out dist
```

`state/catalog.json` 是内部权威状态（schema 3），`state/changes.json` 是持久变更日志（schema 2）。网页读取的是公开契约 `data/catalog.json`、`data/catalog.js`、`data/changes.json`、`data/changes.js` 和 `llms.txt`；这些由 `build` 从已提交元数据确定性生成，并保存在 `gh-pages` 分支中。正式发布还会生成 `data/catalog.bundle.json`：这是给课藏校验更新用的签名目录包，内含与 `data/catalog.json` 逐字节相同的原文。

## 分支和自动化

```text
main ── 元数据采集/处理
│  config.json → 官方目录/详情/标签树 → 规范化/版本比对 → state/*.json
│  .github/workflows/sync.yml
│
└── 当 state 实际更新时，用缓存的同步器运行 build ──▶ gh-pages
                                                    │ index.html / assets/（网页模板）
                                                    │ data/* / llms.txt（编译产物）
                                                    ▼
                                             GitHub Pages 直接提供
```

1. 新建 GitHub 空仓库，把本地两个分支都推上去：`git push -u origin main`、`git push -u origin gh-pages`。
2. **Settings → Pages → Build and deployment → Source** 选择 **Deploy from a branch**，分支选 `gh-pages`、目录选 `/ (root)`。
3. **Settings → Actions → General → Workflow permissions** 允许 **Read and write permissions**。
4. **Settings → Secrets and variables → Actions → New repository secret** 添加 `KECANG_CATALOG_SIGNING_KEY`，值是由发布者离线生成的 Ed25519 32 字节随机种子的 Base64 文本。它只用于给目录签名，和官方账号登录无关；不要把它贴进 Issue、聊天、日志或提交到仓库。
5. 需要立即拉一次最新目录时，在 **Actions → Sync metadata and publish site → Run workflow** 手动运行；或等待定时任务。

仓库里的 `catalog-signing.pub.json` 只保存**公钥**，课藏发布构建会把同一公钥编译进二进制。私钥由仓库拥有者单独保管；轮换密钥时同时更新这里的公钥、课藏信任列表和上面的 Actions Secret。缺少 Secret 时工作流会直接失败，不会悄悄发布未签名目录。

### 自定义抓取时间

编辑 `main` 分支 `.github/workflows/sync.yml` 中唯一一行 cron：

```yaml
- cron: "17 0 * * *"
```

它使用 **UTC**。默认每天在 UTC 00:17（北京时间 08:17）抓取一次；GitHub Actions 的定时任务可能有少量排队延迟。提交这一行修改即生效。需要立即检查时，可在 Actions 中手动运行工作流，不必等待下一次定时。

### 工作流实际做了什么

- **同步器缓存**：`actions/cache` 按 Go 源码和依赖哈希缓存编译好的 `textbook-sync`。源码没变时，日常定时任务直接执行现成二进制，不再 `go test` / `go build`。
- **每次定时或手动运行**：只调用公开元数据接口，生成候选状态；只有 `state/catalog.json`、`state/changes.json` 相对 Git 真有差异时，才提交 `chore(catalog): refresh textbook metadata` 并推送 `main`。
- **网页只在需要时编译**：推送 `main`（例如改了生成器/模板接口），或本次抓取确有元数据提交时，才用缓存的 `textbook-sync build` 从 `gh-pages` 模板 + 新元数据生成页面，并把**编译后的完整站点**提交到 `gh-pages`。定时抓取无变化时不编译网页，直接沿用 `gh-pages` 已有内容。
- 只改 `gh-pages` 上的 HTML/CSS/前端 JS 不需要重新编译数据：它们本身就在运行分支上，数据已经随分支保存；如需强制重新生成数据，可在 `main` 触发一次元数据更新，或本地执行 `build` 后推送 `gh-pages`。
- 工作流唯一的 Secret 是目录签名私钥 `KECANG_CATALOG_SIGNING_KEY`。构建时它只写入 runner 临时文件、权限 `0600`、结束即删除，不进入产物。工作流不运行官方账号登录、PDF 下载、历史对象探测或 Release。

## 仓库结构（main）

```text
cmd/textbook-sync/               命令行：sync（公开元数据） / build（编译站点数据）
internal/textbook/               同步、规范化、官方标签树、版本状态、变更日志、静态数据生成
state/catalog.json               权威元数据状态（schema_version 3）
state/changes.json               持久化变更事件（schema_version 2）
config.json                      官方目录地址与收录筛选
.github/workflows/sync.yml       定时同步、缓存同步器、按变化发布 gh-pages
README.md                        本说明
catalog-signing.pub.json         课藏用于验签的目录公钥（可公开）
```

`gh-pages` 分支只保存 `index.html`、`assets/`、`data/*`、`llms.txt` 和页面说明，不包含 Go 后端或登录逻辑。为了不再出现第二套抓取/认证实现，当前 `main` 已移除旧版的终端登录、PDF 下载和历史对象探测命令；已经补录好的历史版本仍保留在元数据中。需要从官方取 PDF 请使用独立仓库「课藏」。

## 元数据怎么更新

```text
官方目录版本 / 分区 / 教材详情 / 官方标签树（全部公开、无需登录）
                      │
                      ▼
筛选「电子教材」+ assets_document → 规范化书目 + 官方标签分类顺序
                      │
                      ▼
           逐个比对官方文件身份快照
              ├─ 新书 / 新版本 / 下架 / 恢复 / 元数据变化 → 写事件
              └─ 没有变化 → 只刷新核对时间，不产生提交
                      │
                      ▼
state/catalog.json + state/changes.json ──只有更新时──▶ gh-pages 已编译数据
```

### 收录范围和分类

`config.json` 选中官方标签 `ac92c18a-58c8-41da-86a5-f44afe3a90f7`（**电子教材**），资源类型为 `assets_document`。当前目录 3563 条里，命中电子教材标签的有 2909 条，其中 2586 条是有 PDF 的 `assets_document`；另外 323 条 `thematic_course` 和 654 条不带该标签的文档不收录。最初给出的默认筛选链接只是「高中 / 语文 / 统编版」的视图，不是全部目录。

分类名称和顺序来自官方标签树：学段为小学、初中、小学（五•四学制）、初中（五•四学制）、高中、特殊教育；先选学段，再选该学段的学科与版本。官方缺失的字段写「未标注」，不靠书名猜。

### 什么算「更新」

同步器为每本书保存 `versions[]`。版本身份由详情接口里的 PDF 地址、文件大小、官方 MD5、上游更新时间等共同描述；地址变化或官方标注的任一文件标识变化都会追加新快照，旧快照保留。只改标题、封面、标签等展示字段会记 `metadata_changed`，不产生文件版本。

- 官方悄悄替换文件却沿用全部旧标识时，仅靠元数据比对发现不了；因此站点的 MD5 是**官方元数据**，不是本站验证过的内容哈希。
- 详情临时失败会保留旧书目并写入失败列表；只有书目从本次筛选结果消失才标记下架。若匹配到 0 本，程序直接失败，不会清空历史。
- 下架只改状态，不删历史。所有历史版本快照（包括 `origin: "backfill"` 的旧官方对象记录）继续保留并随网页数据发布。

## 命令行

```bash
# 刷新元数据与变更日志；不需要登录，不构建网页、不下载 PDF
go run ./cmd/textbook-sync sync

# 从已提交元数据和 gh-pages 网页模板编译站点
# -site 指向 gh-pages 模板目录；-out 为输出目录
go run ./cmd/textbook-sync build -site ../keji-site -out dist

# 正式发布：额外生成签名包 data/catalog.bundle.json
go run ./cmd/textbook-sync build -site ../keji-site -out dist \
  -signing-key-file /path/to/offline-catalog-signing.key \
  -signing-key-id kecang-catalog-v1
```

`sync` 参数：`-config config.json`、`-state state/catalog.json`、`-changes state/changes.json`、`-report .sync/report.json`。

`sync` 不写入 `gh-pages`，没有 `-site` 参数；它只做元数据。`build` 是纯本地、确定性的编译步骤，不访问网络。不传 `-signing-key-file` 时只生成普通静态站点（便于本地开发）；传了才生成签名包，并校验密钥、时间和写入结果。`-signing-key-id` 默认 `kecang-catalog-v1`。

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

### 签名目录包

`data/catalog.bundle.json` 是公开、可校验的 JSON，不是加密文件。字段为 `schema_version`、`key_id`、`published_at`、`catalog_generated_at`、`catalog_sha256`、`catalog_size`、`catalog_base64`、`signature`。`catalog_base64` 解码后就是同目录 `catalog.json` 的原样字节；`catalog_sha256` 是这些字节的 SHA-256；`signature` 是 Ed25519 签名。签名消息按换行连接：域名 `kecang-catalog-bundle:v1`、`key_id`、`published_at`、`catalog_generated_at`、`catalog_sha256`、`catalog_size`。签名覆盖全部元数据字段和目录原文，任何改动都会导致课藏拒绝。

课藏只信任编译时钉住的公钥，不信任网络下发的公钥；每台设备的发布二进制默认只向本仓库所有者的 GitHub Pages 检查更新。Pages 仍然只是静态文件服务器，课藏用普通 HTTPS GET 下载静态 JSON；校验和防回滚由客户端完成。

测试覆盖公开元数据同步、筛选、官方标签树、失败与下架、变更日志、站点数据契约、`build` 输出和 Ed25519 目录签名。`internal/textbook` 全部为纯 Go 测试；仓库不包含登录态、下载或 PDF 存储测试，因为这些能力只存在于独立的课藏仓库。静态页面在桌面与手机宽度均做过真实浏览器验证，包括跟随系统/浅色/深色主题和已选内容展开。

## 限制与版权

- 上游目录、详情和标签树不是稳定公开 API，可能改版、限流或关闭。失败时保留已有状态并记录原因。
- 元数据中的 MD5/大小是官方声明，可能与实际文件不一致；旧版本也不保证仍能取回。需要可靠内容归档时应在本地另行保存并校验真实文件。
- GitHub Actions 缓存可能被平台按策略淘汰；淘汰后下一次运行会自动重新编译同步器。GitHub Actions、Pages 和仓库配额可能调整。
- 教材版权归原出版机构和平台所有。本项目只提供公开元数据索引与官方入口，不代表官方认可或合作；使用和分享时请遵守平台条款及所在地法律。

提交遵循 Conventional Commits；自动同步提交使用 `chore(catalog): refresh textbook metadata`，自动发布网页使用 `chore(site): publish compiled catalogue`。

## 许可证

本项目以 **GNU General Public License v3.0（GPL-3.0-only）** 发布，完整条款见 [LICENSE](LICENSE)。修改、分发或部署衍生版本时，请遵守 GPLv3 的源码提供与相同许可证要求。

教材内容、官方平台名称与标识、第三方素材不因本项目采用 GPLv3 而被重新授权，仍归各自权利人所有；本项目为非官方索引，与平台方无隶属或合作关系。
