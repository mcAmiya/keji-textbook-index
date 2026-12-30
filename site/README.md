# 课迹 · 电子教材公开目录

> 每一本教材，都有迹可循。

只做一件事：把国家中小学智慧教育平台的电子教材官方元数据，做成一个长期可查的公开目录。

这个项目是纯静态页面，没有后端、没有登录、没有账号态，不托管 PDF。当前版本（2026-12-30）索引 **2586 本在架教材、5770 个官方版本快照（其中 3184 个历史快照）**。

## 能做什么

- **教材目录**：按官方顺序浏览学段、学科、版本。左侧是官方学段顺序：小学、初中、小学（五•四学制）、初中（五•四学制）、高中、特殊教育；右侧按该学段实际存在的官方学科与版本筛选。
- **找书**：可按书名、出版社、ISBN、学科搜索；可切换“只看在架”或包含已下架记录。没有官方标注的字段诚实写“未标注”，不靠标题猜测。
- **看当前版本**：每本书展示官方页面、官方原始 PDF 地址、出版社、ISBN、资源 ID、官方标注大小、官方元数据 MD5、官方更新时间。
- **看历史版本**：详情里列出当前版本和已记录的历史快照（含补录的历史对象），标注来源和官方标注大小/MD5。历史版本是否还能下载，以官方当时是否仍提供对应文件为准。
- **打开公开 PDF**：标题右侧的“打开公开 PDF”直接指向官方当前公开地址；列表可以批量勾选公开版本并在新标签打开。公开版本无需登录。
- **不在这里做的事**：页面不读取浏览器 Cookie/localStorage，不提供历史版本下载，也不保存任何凭据。需要扫码登录并按需取回历史版本时，使用独立的本地应用项目；它不属于本仓库，也不影响本静态站运行。

## 页面结构

- **教材目录**：顶部是紧凑的索引概况与官方分类筛选；每本书按版本逐项展示。已选教材固定在底部，可批量打开公开 PDF 或复制公开地址。
- **版本记录**：显示同步发现的添加、下架、恢复、元数据修订，以及本机补录事件；可按事件类型、书名/资源 ID 筛选，并下载完整变更 JSON。
- **数据**：面向人和 AI 的字段说明与直接下载入口（完整书目 JSON、版本记录 JSON、`llms.txt`）。

## 本地预览

无需 Node 或构建步骤。

```bash
# 在仓库根目录
python3 -m http.server 8766 --directory site
# 打开 http://127.0.0.1:8766/
```

手写的 `index.html`、`assets/style.css`、`assets/app.js` 和 `assets/favicon.svg` 始终在仓库中。`data/catalog.json`、`data/catalog.js`、`data/changes.json`、`data/changes.js` 与 `llms.txt` 由同步器生成、被 Git 忽略，但会随 Actions 部署。

首次克隆后若 `site/data/` 为空，可在仓库根目录运行一次：

```bash
go run ./cmd/textbook-sync sync
```

它只读取公开元数据，不登录、不下载 PDF。已有 `state/catalog.json` 时也可以直接双击 `site/index.html`（`data/*.js` 用普通 `<script>` 载入，支持 `file://`）。

## 发布到 GitHub Pages

1. 仓库推送到 GitHub，默认分支 `main`；分支保护需允许 Actions 机器人推送同步提交。
2. **Settings → Pages → Build and deployment → Source** 选择 **GitHub Actions**。
3. **Settings → Actions → General → Workflow permissions** 选择 **Read and write permissions**。
4. 在 **Actions → Sync textbook metadata → Run workflow** 手动跑一次。

之后工作流按 UTC 00:17 / 06:17 / 12:17 / 18:17（北京时间 08:17 / 14:17 / 20:17 / 次日 02:17）运行：测试 → 只同步公开元数据 → 有变化就提交 `state/` → 部署整个 `site/` 目录。不需要 Secret、官方登录态，也不使用 Release。

## 数据文件

- `data/catalog.json`：顶层为 `schema_version`、`generated_at`、`source`、`catalog`、`stats`、`taxonomy`、`books`。`books[]` 包含 `id`、`active`、各时间字段、`metadata` 和 `versions[]`。
- `data/changes.json`：`schema_version`、生成的变更列表；每条记录包含事件类型、时间、书籍标识、说明和版本信息。
- `data/catalog.js` / `data/changes.js`：同样内容包成 `window.CATALOG = ...` / `window.CHANGES = ...`，供静态页面跨 `file://` 读取。
- `llms.txt`：给 AI 的简短说明、字段解释和官方资源入口。

`versions[]` 按从旧到新记录；`md5` 是**官方详情接口返回的元数据**，不是本站下载校验后的哈希，官方旧详情可能滞后于实际文件，因此页面始终标为“官方 MD5（元数据）”。公开数据不含 PDF、不含任何本机路径或登录态。

## 分类与同步规则

官方筛选、更新判定、历史快照补录、维护命令和数据 schema 的完整说明在仓库根目录的 [README](../README.md#共享的元数据引擎)。要点：

- 收录官方“电子教材”标签下的 `assets_document`，共 2586 本；不混入 `thematic_course` 或未打该标签的文档。
- 分类名称与顺序取官方标签树，不按书名推断。
- 当前版本来自公开详情；历史快照由维护者在本机运行 `backfill` 用官方登录态探测，只读对象大小、ETag 和修改时间，不下载正文，也不会进入定时 Actions。
- 只改展示元数据不产生文件版本；地址、大小、官方 MD5、上游更新时间任一变化才追加版本。详情临时失败不误判下架，异常空目录不会清空历史。

## 维护与测试

```bash
# 在仓库根目录
go test ./... -count=1
go vet ./...
go run ./cmd/textbook-sync sync
```

本页面的回归检查覆盖桌面与手机宽度：官方学段/学科/版本筛选顺序、搜索、详情版本、公开 PDF 批量打开、历史补录筛选、手机横向布局。测试在真实元数据快照上运行；Actions 中的定时测试不需要登录。

## 限制

- 官方目录或 CDN 地址可能变化；公开 PDF 能否打开取决于官方当时返回的内容。
- 这里不提供历史文件的托管或镜像；旧地址可能需要登录或已被替换。
- 这是非官方索引，不代表平台认可或合作。教材版权归原出版机构和平台所有，请遵守平台条款及当地法律。
