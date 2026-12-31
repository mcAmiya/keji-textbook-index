# 课迹 Keji · 中小学电子课本目录

**2,586 本现行电子教材，5,770 条版本记录，打开网页就能查。**

覆盖小学、初中、高中与特殊教育，按官方学段、学科、版本分类；不用安装、不用登录，现行公开的 PDF 点开就能看。历史版本可用[课藏](https://github.com/mcAmiya/kecang-textbook-vault/releases/latest)在本机用官方 App 扫码后取回。

**在线访问：<https://mcAmiya.github.io/keji-textbook-index/>**

## 本分支的技术说明

这是课迹的网页分支，由 GitHub Pages 直接提供。网页只读取同分支上的静态数据，不需要运行 Go、不需要后端，也不需要任何登录态或 Secret。

- **`main` 分支**：课迹的公开元数据同步、版本比对、变更日志和静态数据编译器，账号凭据与 PDF 下载不在那里。
- **`gh-pages` 分支（本分支）**：手写网页模板 `index.html` / `assets/`，以及已经编译好的 `data/*`、`llms.txt`。GitHub Actions 只在元数据真正更新（或 `main` 代码/模板接口更新）时重新编译并提交本分支；日常抓取无变化直接复用这里的结果。
- 需要在本机用官方 App 扫码并按需取回当前/历史 PDF 的是另一个独立仓库[「课藏」](https://github.com/mcAmiya/kecang-textbook-vault)，它消费课迹发布的公开目录。

## 直接查看

Pages 地址：`https://<你的 GitHub 用户名>.github.io/keji-textbook-index/`

本地预览（静态文件，无构建步骤）：

```bash
python3 -m http.server 8766
# 打开 http://127.0.0.1:8766/
```

首次克隆本分支时，`data/*.js` 已随仓库存放，因此可以直接打开；它们也可在 `file://` 下工作。数据更新时间以页面“最近同步”和 `data/catalog.json` 的 `generated_at` 为准。

## 页面能做什么

- **教材目录**：按官方标签树的顺序，先选学段，再选该学段的学科与版本。另有“全部学段”入口可以一次浏览全目录；官方缺失的字段诚实写“未标注”，不靠书名猜测。
- **目录全量显示**：教材目录没有分页或“显示更多”，**2586 本**一次全部渲染，搜索与筛选按当前条件重建列表。
- **搜索与筛选**：搜书名、出版社、ISBN、学科；学段、学科、版本、在架状态、排序可组合；支持 `/` 快捷聚焦搜索框。
- **详情与版本**：一本书的当前版本和已记录的历史快照都在详情里，显示官方标注的大小、MD5、上游更新时间和记录来源。旧的快照不删除；历史文件是否仍能取回取决于官方，本站不托管。
- **公开 PDF**：当前公开文件按官方配置 `web_config.json` 的公开节点列表随机选起点；打开前先用 `HEAD no-cors` 做可达性预检，节点网络不可达会自动换下一个，全部失败才提示当前网络无法连接官方 PDF，不会留下空白窗口。跳转使用 `no-referrer`（页面、占位页和外链三层处理），不向官方 CDN 发送第三方来源页，避免因防盗链被误判为 403。可勾选多本，底部批量栏提供“查看已选 / 收起已选”、清空和打开。已选清单从批量栏上方展开，只列书名、版本和逐项移除；一次最多打开 12 本，浏览器可能会拦截连续弹窗；请允许本站打开弹窗。
- **版本记录分批渲染**：展示添加、新版本、下架、恢复、元数据修订和历史补录事件。完整 JSON 仍随页面一次性下发，但页面初始只渲染最新 **60 条**；点击“显示更多”每次再追加 60 条，并显示已渲染 / 总数。更换事件类型或搜索条件会回到第一批，也可下载完整 JSON。
- **主题**：跟随系统（默认，系统中深浅色变化时实时跟随），或手动选择浅色/深色并保存偏好。主题初始化在首屏样式前执行，避免闪白；偏好只以 `keji.theme.v2` 存在浏览器 `localStorage`，旧的 `keji-theme` 会被清理，不读取或保存任何账号凭据。
- **数据与 AI**：页面“数据”区提供面向人的字段说明、`llms.txt` 和完整 JSON 下载入口。

页面不读取 Cookie 或任何登录态，不包含登录、下载 PDF、代理或 Release 逻辑。教材封面来自官方 CDN；断网或被拦截时回退到渐变占位，不出现破图。

## 历史版本为什么不能在这个网页下载

课迹是公开静态站点，只保存官方目录与版本元数据：它不存储 PDF，不接收、代持或转发任何人的官方登录态，也不能替用户向官方签署下载请求。历史版本通常需要已登录的官方账号，部分对象只对本人账号可读，因此历史文件不能由这个公开网页直接取回；当前公开返回的文件仍可直接打开官方地址。

需要历史版本时，请把[课藏](https://github.com/mcAmiya/kecang-textbook-vault)下载到自己的电脑，用官方「智慧中小学」App 扫码后由课藏直接向官方取回。登录凭据与 PDF 都只留在本机，不经过课迹的服务器或仓库；课藏只读取课迹发布的签名元数据，不会重复抓取官方目录，也不会把 PDF 或凭据上传到任何仓库。网页的版本记录区和每本书的版本快照说明里都写明了这一点。

## 分支里的文件

```text
index.html       网页入口（在首屏样式前加载 app.js，先应用主题，DOM 就绪后再挂载目录）
assets/          手写的 style.css / app.js / favicon.svg
data/            编译产物：catalog.json、catalog.js、changes.json、changes.js
llms.txt         编译产物：给 AI 的目录说明
README.md        本说明
.nojekyll        告诉 GitHub Pages 不要把静态站当 Jekyll 项目处理
```

`data/*` 与 `llms.txt` 由 `main` 上的 `textbook-sync build` 从已提交的元数据生成，**不要在本分支手改**；下一次发布会被覆盖。要改界面，只改 `index.html`、`assets/` 和本说明，然后直接提交到 `gh-pages` 即可，现有数据继续有效。如果改动需要新的数据字段，则在 `main` 改生成器并推送，工作流会重新编译本分支。

## 发布与更新

在 `main` 仓库：

1. 首次把两个分支推送到 GitHub：`git push -u origin main`、`git push -u origin gh-pages`。
2. **Settings → Pages → Build and deployment → Source** 选 **Deploy from a branch**，Branch 选 `gh-pages`，目录选 `/ (root)`。
3. **Settings → Actions → General → Workflow permissions** 允许 **Read and write permissions**，让工作流可以提交元数据和编译后的网页。
4. 需要立即同步时在 **Actions → Sync metadata and publish site → Run workflow** 手动运行；定时抓取时间由 `main` 的 `.github/workflows/sync.yml` 唯一一行 cron 决定。

工作流会缓存编译好的同步器；元数据有实际差异才提交 `main`，随后再用该同步器编译并提交本分支；抓取无变化不重新编译，直接沿用本分支已有产物。不运行登录、PDF 下载或 Release。

## 数据约定

- `data/catalog.json`：`schema_version`、`generated_at`、`source`、`asset_hosts`、`catalog`、`stats`、`taxonomy`、`books`。每本书包含 `id`、`active`、时间字段、`metadata`、`versions[]`。`asset_hosts` 是本次同步从官方配置读取的公开节点顺序。
- `metadata.official_pdf_url` 是当前公开 PDF 的主地址（官方公开列表的第一节点）；`metadata.official_pdf_urls` 保留按官方公开节点顺序展开的候选地址，供网页随机起点、可达预检和回退。`metadata.cover_url` 等规范资源地址也跟随官方公开列表第一节点。官方对登录用户使用私有节点并随机选路；课藏读取同一份候选列表，在本机登录态下按序检测并回退。
- `data/changes.json`：持久化变更事件列表；每条包含类型、时间、书籍标识、版本信息和说明。
- `data/catalog.js` / `data/changes.js`：把同样内容赋给 `window.__BOOK_CATALOG__` / `window.__BOOK_CHANGES__`，供 `file://` 下加载。
- `versions[]` 从旧到新记录。`md5` 与 `file_size` 是**官方元数据声明**，不是本站验证过的下载哈希；官方旧详情可能滞后于实际文件，因此界面标为“官方 MD5（元数据）”。
- 公开数据不含 PDF、本机路径、账号信息或登录态。

## 限制与版权

官方目录、节点配置或 CDN 可能变化，公开 PDF 是否能打开以官方实时返回为准。跨域 `no-cors` 预检只能判断节点网络层是否可达，不能读取官方 HTTP 状态码；节点可达但文件返回 403 或要求登录时，浏览器可能跳到官方地址并由官方给出最终提示。官方还可能对第三方来源页做防盗链：带课迹 `Referer` 的请求会 403，手动粘贴链接不带 `Referer` 则正常；本站已全局声明 `no-referrer` 并让官方外链带 `noreferrer`，避免这种误拦截。本页面是静态索引，不是官方产品，也不代表平台认可或合作。教材版权归原出版机构和平台所有，使用与分享请遵守平台条款和所在地法律。

更完整的采集规则、数据 schema 和维护命令见 `main` 分支的 README。
