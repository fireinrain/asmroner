# asmroner

基于 [Bubbletea](https://github.com/charmbracelet/bubbletea) + [beep/v2](https://github.com/gopxl/beep) 的 asmr.one 命令行浏览播放器：在终端里搜索、浏览、收听、评分与整理 ASMR 作品，无需打开浏览器。

- 全键盘操作，13 套主题配色可随时切换，窄终端自动降级布局
- 八个标签页：浏览 / 最近播放 / 热门推荐 / 分类检索 / 播放列表 / 我的收藏 / 设置 / 账户
- 内置播放引擎（MP3 / FLAC / WAV / OGG），支持音量、倍速、精确 seek、断点续播
- 本地 SQLite 缓存作品元数据、收听记录、播放列表与搜索历史，离线也能翻阅
- 半块字符渲染封面，按需加载，内存 LRU 缓存
- 全局代理（http / https / socks5 / socks5h）、音频缓存上限（LRU 自动清理）
- 所有配置、数据库、日志与缓存统一存放在 `~/.asmroner`
- 内置 `:version` / `:update` / `:uninstall` 命令，配合跨平台安装脚本

<details>
<summary>点击展开界面截图</summary>

![](docs/screenshots/screenshot-01.jpg)

![](docs/screenshots/screenshot-02.jpg)

![](docs/screenshots/screenshot-03.jpg)

![](docs/screenshots/screenshot-04.jpg)

![](docs/screenshots/screenshot-05.jpg)

![](docs/screenshots/screenshot-06.jpg)

![](docs/screenshots/screenshot-07.jpg)

![](docs/screenshots/screenshot-08.jpg)

![](docs/screenshots/screenshot-09.jpg)

</details>

## 安装

### macOS / Linux

```bash
curl -fsSL https://raw.githubusercontent.com/fireinrain/asmroner/main/scripts/install.sh | sh
```

脚本会读取最新 Release，按当前系统与架构下载对应二进制，优先安装到 `/usr/local/bin`（无写权限时退回 `~/.local/bin`）。可用环境变量调整：

| 变量 | 作用 |
| --- | --- |
| `ASMRONER_VERSION` | 指定版本（如 `0.1.0`），默认取最新 Release |
| `ASMRONER_INSTALL_DIR` | 指定安装目录，默认 `/usr/local/bin` 或 `~/.local/bin` |

Linux 播放依赖 ALSA 运行库（发布包以 CGO 链接 `libasound`）：

```bash
# Debian / Ubuntu
sudo apt install libasound2
# Fedora / RHEL
sudo dnf install alsa-lib
# Arch
sudo pacman -S alsa-lib
```

### Windows

```powershell
irm https://raw.githubusercontent.com/fireinrain/asmroner/main/scripts/install.ps1 | iex
```

默认安装到 `%LOCALAPPDATA%\asmroner\bin` 并写入用户 PATH，同样支持 `ASMRONER_VERSION` 与 `ASMRONER_INSTALL_DIR`。

### 手动下载

从 [Releases](https://github.com/fireinrain/asmroner/releases) 下载对应平台归档（`linux` / `darwin` / `windows` × `amd64` / `arm64`），解压后把 `asmroner`（Windows 为 `asmroner.exe`）放入 PATH，`checksums.txt` 可用于校验。

### 从源码构建

```bash
make build          # 产物 bin/asmroner（CGO_ENABLED=0 静态二进制）
./bin/asmroner
# 或
go install github.com/fireinrain/asmroner/cmd/asmroner@latest
```

## 更新、卸载与版本

版本查看、升级与卸载都内置在播放器里，通过命令面板（`:` 进入）执行，不再提供独立的 CLI 子命令：

| 命令 | 说明 |
| --- | --- |
| `:version` | 显示当前版本、Go 运行时与平台信息 |
| `:update check` | 只检查是否有新版本，不下载 |
| `:update` | 检查并安装最新版本，自动校验 SHA256 后替换当前二进制，重启后生效 |
| `:update force` | 忽略版本比较，强制重新安装最新版本 |
| `:uninstall` | 删除二进制，保留 `~/.asmroner` 下的配置与数据（需输入 `yes` 确认） |
| `:uninstall yes --all` | 完整卸载：二进制与 `~/.asmroner` 配置、数据库、缓存一并删除 |

`:update` 需要能访问 GitHub API 与 Release 下载地址，网络受限时可先设置 `proxy`（见下文）或手动下载替换。`:uninstall` 会要求输入 `yes` 确认，默认仅删除二进制，配置与数据保留；`yes --all` 才会连同数据目录一起删除。

### 命令行参数

| 参数 | 说明 |
| --- | --- |
| `--mirror <名称或地址>` | 镜像：`asmr-200`（默认）/ `asmr-one` / `asmr-100` / `asmr-300`，也可传完整 API 地址 |
| `--theme <主题>` | 启动时覆盖主题，可选值见「主题配色」 |
| `--no-cover` | 关闭封面渲染 |
| `--cache-dir <目录>` | 覆盖音频缓存目录 |
| `--no-tui` | 不进入 TUI，输出配置、登录状态与连通性探测结果 |

## 界面与键位

顶部为标签栏与标题，中间是列表 / 详情，底部为播放条、进度条与提示行。

### 全局

| 键 | 作用 |
| --- | --- |
| `1` `2` `3` | 浏览 / 最近播放 / 热门推荐 |
| `4` | 随心听（进入后按 `enter` 随机挑选作品并展示音轨列表） |
| `5` | 分类检索（标签、社团、声优） |
| `6` `7` `8` `9` | 播放列表 / 我的收藏 / 设置 / 账户 |
| `tab` / `shift+tab` | 在任意页面循环切换顶部标签（输入框内除外） |
| `v` | 任意页面回到播放页（有播放内容时才生效，`esc` 返回原页面） |
| `R` | 开启 / 关闭随心听（开启时自动跳到随心听页） |
| `/` | 搜索（输入 RJ/VJ/BJ 编号直接打开详情） |
| `:` | 命令面板 |
| `?` | 帮助面板 |
| `space` | 播放 / 暂停 |
| `n` / `p` | 下一首 / 上一首 |
| `←` `→` | 后退 / 前进 5 秒 |
| `[` `]` | 后退 / 前进 30 秒 |
| `+` `-` | 音量 ±5% |
| `m` | 静音切换 |
| `<` `>` | 倍速 ±0.1x（0.5x–2.0x） |
| `r` | 刷新当前视图 |
| `q` / `ctrl+c` | 退出（自动保存播放进度） |

### 列表

| 键 | 作用 |
| --- | --- |
| `j` `k` / `↑` `↓` | 移动光标 |
| `ctrl+d` `ctrl+u` / `PgDn` `PgUp` | 翻页移动 |
| `g` / `G` | 跳到首项 / 末项 |
| `enter` | 打开详情 |
| `P` | 打开详情并立即播放 |
| `a` | 加入播放列表 |
| `f` | 评分（1–5 星） |
| `l` | 循环切换收听状态（想听→在听→听过→重听→搁置） |
| `s` / `S` | 切换排序字段 / 升降序 |
| `ctrl+←` `ctrl+→` | 上一页 / 下一页 |
| `x` | 从当前播放列表移除（仅播放列表内） |
| `d` | 删除当前播放列表（需输入 `yes` 确认） |
| `D` | 删除当前作品评分（仅“我的收藏”，需登录并输入 `yes` 确认） |

### 详情

| 键 | 作用 |
| --- | --- |
| `j` `k` | 切换音轨 |
| `t` / `T` | 依次切换文件分类（全部→音频→字幕→图片→文档→其他），`T` 反向 |
| `enter` | 播放选中音轨（有断点则从断点继续；非音频文件仅提示不可播放） |
| `P` | 整部作品顺序播放 |
| `c` | 显示 / 隐藏封面 |
| `esc` / `b` | 返回列表 |

### 播放页

播放页是一个覆盖层，不改变当前所在的标签页，所以随时能进、随时能退：

| 入口 | 说明 |
| --- | --- |
| `v` | 任意页面直接进入播放页（无播放内容时提示先点播，不会打开空白页） |
| 点击底栏播放信息行 | 与 `v` 等价，鼠标用户可一键回到播放页 |
| `:np` | 命令面板写法，别名 `now` / `playing` |

- 进入时底层标签页保持不变，`esc` / `v` 关闭后回到你原来那一页；`tab` 则关闭播放页并切到下一个标签
- 有播放内容时，底栏播放信息行会显示 `v 播放页` 提示，提示行也会把 `v 播放页` 排在最前面，窄终端截断后依然可见
- 从随心听页进入的播放页按 `esc` 会回到当前作品的音轨列表（保留随心听）；从其他页面进入则回原页面

### 播放列表页

| 键 | 作用 |
| --- | --- |
| `enter` | 打开列表内容 |
| `c` | 新建播放列表 |
| `e` | 重命名 |
| `d` | 删除（需输入 `yes` 确认） |
| `L` | 点赞 / 取消点赞（需登录） |
| `R` | 重新拉取远端列表 |

### 账户页

默认以访客 `guest/guest` 自动登录，无需任何配置即可使用播放、评分、收藏等功能：

- 启动时自动校验已有 token；失效则静默重新登录访客，自定义账户则提示重新输入密码
- 运行中任意请求遇到 `401` 会自动重登并重试原请求，播放中的音轨在恢复后继续播放
- 在账户页填写自己的用户名与密码（`↑/↓` 切换字段，`tab` 仍用于切换顶部标签）后 `enter` 登录即可切换到自定义账户
- 服务端开放注册时，账户页按 `ctrl+r` 可切换到注册模式，填两次密码后 `enter` 注册并自动登录
- 配置文件只保存 `user_name` 与 `token`（权限 `0600`），密码仅在内存中使用，永不落盘
- `:logout` 会清空会话并自动回落到访客模式

### 最近播放 / 热门推荐 / 分类检索

| 页面 | 入口 | 说明 |
| --- | --- | --- |
| 最近播放 | `2` | 完全基于本地 `history` 表，未登录同样可用，不分页；`d` 移出选中作品、`D` 清空全部记录（均需输入 `yes` 确认，播放断点保留） |
| 热门推荐 | `3` | 请求 `/api/recommender/popular`，可按关键字过滤 |
| 分类检索 | `5` | 标签 / 社团 / 声优三组数据本地缓存，`1` `2` `3` 或 `←/→` 切换分组，`F` 过滤（`esc` 先清筛选再退出），`enter` 打开对应作品列表 |

### 随心听与相似推荐

随心听是独立的顶部标签页（`4`），使用随机接口挑选作品。进入页面不会自动播放：按 `enter`
随机挑选一部作品并展示音轨列表，选中音轨后再按 `enter` 才进入播放页播放。页面顶部展示当前作品的
RJ 号、标题、评分、社团、销量、时长、发售日、声优与标签，下方是音轨列表；选中的音频带字幕时，
右侧会展示字幕预览：

| 键 | 作用 |
| --- | --- |
| `4` | 打开随心听页（不会自动播放） |
| `enter` | 未挑选作品时随机挑选并展示音轨列表；已有列表时播放选中的音轨 |
| `j` `k` / `↑` `↓` | 在音轨列表中移动光标 |
| `ctrl+d` `ctrl+u` / `←` `→` | 按页移动光标 |
| `N` | 换一部作品（播放中则直接切换播放） |
| `t` / `T` | 切换音轨分类（全部 / 音频 / 字幕 / 图片 / 文档 / 其他） |
| `R` | 开启并跳到随心听页 / 关闭随心听（其他页面同样可用） |
| `space` / `n` / `p` | 暂停播放 / 下一首 / 上一首 |

- 优先使用登录后的个性化推荐，未登录时回退随机作品；开始播放后一部播完自动加载下一部，加载失败自动停止
- 音轨行首的类型标记为「音 / 文 / 图 / 档」，带字幕的音频在行末额外标记「字」，选中后右侧面板展示字幕内容预览
- 在随心听页播放当前作品的音轨不会关闭随心听；在随心听播放页按 `esc` 返回会回到当前作品的音轨列表（不会关闭随心听）；在其他页面点播别的作品会自动关闭随心听
- 播放页（`v`）底部展示相似推荐（`/api/recommender/item-neighbors`），`j` `k` 选择、`enter` 打开详情，`r` 换一批

## 主题配色

内置 13 套配色，在设置页的主题行按 `←` `→` 可实时预览，也可用 `:theme <主题>` 或 `--theme <主题>` 切换；选中后会写入 `config.toml`，下次启动仍生效。

| 主题 | 名称 | 风格 |
| --- | --- | --- |
| `dark` | 暗夜紫 | 默认，深色底 + 紫色徺彩 |
| `light` | 晨雾白 | 亮底高对比，适合白天环境 |
| `nord` | 北境蓝 | 冷色蓝青，寒冷宁静 |
| `dracula` | 德古拉 | 魔幻紫 + 亮粉红 |
| `gruvbox` | 暖沙棕 | 暖黄横调，看久不累 |
| `tokyo` | 东京夜 | 夜景微光感 |
| `catppuccin` | 猫猫浅紫 | 柔和低饱和 |
| `solarized` | 日光青 | 经典低对比青灰 |
| `rosepine` | 玫瑰松林 | 暗紫底 + 玫瑰紫与海水青 |
| `everforest` | 常青林 | 林间绿调，温柔自然 |
| `kanagawa` | 神奈川浪 | 和风墨色，海浪蓝与藤紫 |
| `onedark` | 午夜原子 | Atom One Dark 经典配色 |
| `synthwave` | 霓虹赛博 | 霓虹紫 + 沙滩青的高徺彩 |

## 命令面板

`:命令 参数`，常用命令：

| 命令 | 示例 | 说明 |
| --- | --- | --- |
| `sort` | `:sort rating` | 按字段排序（最新收录/发售日期/评分/销量/评价数/价格/平均星级/随机/稳定随机/ID） |
| `order` | `:order asc` | 排序方向 |
| `page` | `:page 3` | 跳转页码 |
| `goto` | `:goto RJ012345` | 打开指定作品（也支持 `:play`） |
| `np` | `:np` | 回到播放页（也支持 `:now` / `:playing`） |
| `filter` / `search` | `:filter 耳语 $tag:舔耳$` | 搜索，支持命名空间语法 |
| `vol` | `:vol 60` | 音量 0–100 |
| `speed` | `:speed 1.5` | 倍速 0.5–2.0 |
| `theme` | `:theme rosepine` | 切换主题，不带参数时提示当前主题与全部可选值 |
| `mirror` | `:mirror asmr-one` | 切换镜像（也可传完整 API 地址），立即重建客户端 |
| `proxy` | `:proxy http://127.0.0.1:7890` | 设置代理，`:proxy off` 关闭，`:proxy detect` 自动读取系统代理 |
| `cover` | `:cover off` | 开关封面 |
| `cache` | `:cache clear` | 清理音频缓存 |
| `repeat` | `:repeat all` | 循环：`off` / `one` / `all` |
| `shuffle` | `:shuffle` | 随机播放开关 |
| `tag` | `:tag 12` | 浏览标签作品 |
| `circle` | `:circle <社团 ID>` | 浏览社团作品 |
| `va` | `:va <声优 ID>` | 浏览声优作品 |
| `popular` | `:popular 耳语` | 热门推荐 |
| `neighbors` | `:neighbors RJ012345` | 相似作品 |
| `radio` | `:radio` / `:radio off` | 开启 / 关闭随心听 |
| `recent` | `:recent` | 打开最近播放；`:recent clear` 清空全部记录（需 `yes` 确认） |
| `vote` | `:vote 12 up` | 标签投票（需登录，`up` / `down`） |
| `sleep` | `:sleep 30` | 睡眠定时（分钟，最后 10 秒淡出；`:sleep off` 取消） |
| `login` / `logout` | `:logout` | 登录 / 退出登录 |
| `stats` | `:stats` | 本地收听统计 |
| `version` | `:version` | 查看版本、运行时与平台 |
| `update` | `:update check` | 检查更新；`:update` 安装，`:update force` 强制重装 |
| `uninstall` | `:uninstall` | 输入 `yes` 删除二进制；`yes --all` 连同数据目录 |

## 搜索语法

搜索框或 `:filter` 中可直接混用以下命名空间片段：

```
耳语 $tag:舔耳$ $va:小铃$ $circle:静音工作室$ $rate:4-5$ $price:0-1000$ $sell:1000-$ $duration:30-90$ $age:all$ $lang:zh$
```

- `$tag:xxx$` 标签，`$-tag:xxx$` 排除标签
- `$rate:` 评分区间，`$price:` 价格区间，`$sell:` 销量区间，`$duration:` 时长（分钟）区间，`-` 留空表示开区间
- `$age:` 年龄分级，`$lang:` 语言

## 配置文件

所有状态集中在 `~/.asmroner`（可用环境变量 `ASMRONER_HOME` 指向其它目录，便于便携部署）：

| 用途 | 路径 |
| --- | --- |
| 配置 | `~/.asmroner/config.toml`（首次保存时以 `0600` 写入） |
| 数据库 | `~/.asmroner/asmroner.db` |
| 日志 | `~/.asmroner/asmroner.log`（JSON，TUI 不写 stdout） |
| 音频缓存 | `~/.asmroner/cache/` |

```toml
mirror = "asmr-200"
api_base = ""            # 非空时优先于 mirror
token = ""               # 登录后自动写入，请勿外泄
user_name = ""           # 留空即访客模式，填写后使用自定义账户
volume = 0.8
speed = 1.0
theme = "dark"
proxy = ""               # http:// / https:// / socks5:// / socks5h://
cache_max_size = "2GB"   # 音频缓存上限，0 表示不限制
user_agent = ""
locale = "zh-CN"
page_size = 24
download_dir = ""
```

### 全局代理

`proxy` 支持 `http`、`https`、`socks5`、`socks5h` 四种协议，覆盖 API 请求、封面、音频流与 `:update` 下载：

```toml
proxy = "http://127.0.0.1:7890"
# proxy = "https://user:pass@proxy.example.com:8443"
# proxy = "socks5://127.0.0.1:1080"
# proxy = "socks5h://127.0.0.1:1080"   # DNS 也走代理
```

省略协议前缀时按 `http://` 处理（例如 `127.0.0.1:7890`）。留空表示不显式设置，由 Go 默认行为读取 `HTTP_PROXY` / `HTTPS_PROXY` / `ALL_PROXY`。运行中可用 `:proxy <地址>` 即时切换，`:proxy off` 关闭。

`proxy` 为空时启动会自动探测系统代理（macOS 读取 `scutil --proxy`，Windows 读取 WinHTTP，其它平台读取 `*_PROXY` 环境变量）。探测到后会先用该代理真实请求一次 `/api/health`：

- 能连通：自动写入 `config.toml` 并立即生效，状态栏提示“已自动启用系统代理 …”
- 不能连通：不改动现有配置，设置页常驻提示“系统代理无法联通网络”，此时可手动填写代理地址（代理不必在本机，局域网远端地址同样可用）

设置页的「系统代理」一行按 enter，或执行 `:proxy detect`，可随时重新探测。已经配置 `proxy` 时自动探测会完全跳过，始终以用户配置为准。

### 缓存上限与 LRU 清理

`cache_max_size` 支持 `B` / `KB` / `MB` / `GB`（大小写不敏感，允许小数，如 `512MB`、`1.5GB`），默认 `2GB`：

- 每次缓存命中或下载完成后，按文件访问时间（mtime）从旧到新淘汰，直到占用低于上限
- 正在播放的文件、以及 24 小时内的 `.part` 临时文件不会被删除，避免打断播放
- 设为 `0` 表示不限制，不做自动清理

运行中可用 `:cache` 查看占用与上限，`:cache 1GB` 修改上限并持久化，`:cache clear` 清空缓存。

## 常见问题

**启动后列表一直转圈 / 提示网络错误？**
镜像域名可能被网络环境阻断。先运行 `asmroner --no-tui` 查看“连通性”一行；如不可用，尝试 `--mirror asmr-one` 等其它镜像，或在配置文件中设置 `proxy`。

**代理不生效？**
确认地址带协议前缀且端口正确；`socks5` 只代理 TCP，`socks5h` 会把 DNS 解析也交给代理解析（域名被墙时优先选它）。运行 `asmroner --no-tui` 会打印当前代理。

**没有声音？**
音频通过 HTTP 流式下载后由 beep 播放，首次播放需要等待缓冲。检查系统音量与 `:vol` 设置，`m` 可切换静音；FLAC 大文件首播会稍慢。

**封面显示乱码 / 占满屏幕？**
部分终端不支持图形协议，程序会自动降级为半块字符。若仍异常，可用 `--no-cover` 关闭，或 `:cover off`。

**登录失败？**
确认镜像可访问且账号密码正确；登录后 token 保存在配置文件中，`401` 会自动登出并提示，按 `5` 重新登录。

**如何清理磁盘占用？**
`:cache clear` 清空音频缓存；`:cache` 查看当前占用，`cache_max_size` 控制自动清理上限。`:uninstall yes --all` 可连同配置、数据库、缓存一次性删除。

**终端太窄显示不全？**
宽度小于 100 列时自动隐藏右侧详情面板，小于 70 列使用紧凑播放条；仍建议 ≥ 80×24。

## 开发

```bash
make fmt     # gofmt -s -w .
make vet     # go vet ./...
make test    # go test -race -count=1 ./...
make build   # 静态二进制
```

代码结构：`cmd/asmroner`（入口）、`internal/api`（客户端与端点）、`internal/store`（SQLite）、`internal/player`（播放引擎）、`internal/ui`（Bubbletea 界面）、`internal/config`（配置）、`internal/logx`（日志）。