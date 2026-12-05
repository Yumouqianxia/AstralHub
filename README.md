# 星枢 · AstralHub

**多游戏纯后台自动化中枢** — 基于 **Tauri 2 + Go Sidecar + 内置 Yotta 引擎** 构建的 Windows x64 原生桌面应用。

星枢将工作流调度、可视化参数配置、插件配置中心、实时日志终端与引擎生命周期托管整合为一体，开箱即用，支持任意游戏空间自定义与整包拖拽导入。

---

## 核心特性

- **原生轻量桌面端（Tauri 2 + WebView2）**
  - 系统托盘常驻、单实例唤醒、深海曜石（Dark）与晨雾瓷白（Light）双主题一键切换。
  - 关闭主窗口默认最小化至托盘，右键托盘菜单「退出星枢」可安全停止全部托管进程。
- **内置纯净 Yotta 引擎与图形化编辑器**
  - 安装包直接内嵌纯净版 Yotta 运行环境（`Yotta.CLI.exe`、`Yotta.exe`、WGC 后台采集组件与 Worker），不含任何特定游戏插件或工作流，安装即绿灯在线。
  - 支持在星枢内一键点击 **「打开 Yotta 编辑器」**：自动释放后台引擎写锁并启动内置 `Yotta.exe` 图形界面自定义/编排工作流；关闭编辑器窗口后星枢自动恢复后台引擎连接，零冲突。
- **拖拽 `.zip` 游戏整合包一键导入**
  - 支持直接将 `.zip` 整合包、`.yotta-workflow` 工作流或 `.ynp` 插件拖入星枢窗口任意位置。
  - 若压缩包内含 `.ynp` 插件，导入后自动无感重启托管的 Yotta 引擎使节点与插件配置面板立即生效。
  - 支持在 `.zip` 中附带 `astralhub-pack.json`，自动创建游戏空间标签、自定义图标并按顺序挂载任务队列。
- **可视化参数与插件配置中心**
  - 自动解析每个工作流的独立参数，提供结构化开关、下拉选择、数字步进器、词条标签多选与实时自动保存。
  - 独立「插件配置」标签页，支持可视化开关、按键点击录制键帽与一键恢复默认配置。
- **GitHub Releases 热更新**
  - 点击左下角版本号即可检查最新 GitHub Release、查看更新日志、可选配置加速镜像（不可用时自动回退直连）、自动校验 `SHA-256` 并一键安装升级，用户空间与工作流数据 100% 保留。

---

## 快速开始

1. 前往 [Releases](https://github.com/Yumouqianxia/AstralHub/releases) 下载最新 Windows 安装包 `AstralHub_x.x.x_x64-setup.exe` 并安装。
2. 启动 **AstralHub**，等待右上角状态胶囊变为绿灯 **`引擎在线`**。
3. **导入任务**：
   - **整包导入（推荐）**：直接把 `.zip` 游戏整合包拖入窗口，自动完成插件安装、引擎重载、游戏空间创建与队列挂载；
   - **手动导入 / 编排**：点击左侧 `＋` 创建游戏空间 → 点击 `＋ 挂载` 导入 `.yotta-workflow` / `.ynp`，或点击 **「打开 Yotta 编辑器」** 自行创作工作流。
4. 勾选需要执行的任务、拖拽调整顺序，点击 **「按顺序启动已勾选」**（或点击卡片右侧播放按钮单项启动）。

---

## `.zip` 游戏整合包规范

将插件、工作流与可选配置文件打成标准 `.zip` 即可（文件放在根目录或单层子目录内均可自动识别）：

```text
示例游戏整合包.zip
├── astralhub-pack.json        # 可选：声明游戏标签、图标与默认队列顺序
├── icon.png                   # 可选：游戏空间自定义图标（<= 512 KB）
├── plugins/
│   └── example-plugin.ynp     # 任意位置的 .ynp 插件包（自动优先导入并重载引擎）
└── workflows/
    ├── 01-daily.yotta-workflow
    └── 02-farm.yotta-workflow
```

`astralhub-pack.json` 示例：

```json
{
  "schemaVersion": 1,
  "game": {
    "id": "demo-game",
    "name": "示例游戏",
    "iconText": "示",
    "iconFile": "icon.png",
    "subtitle": "纯后台自动化任务套件"
  },
  "tasks": [
    {
      "file": "workflows/01-daily.yotta-workflow",
      "title": "每日一条龙",
      "subtitle": "日常清体与领奖",
      "enabled": true
    },
    {
      "file": "workflows/02-farm.yotta-workflow",
      "enabled": false
    },
    {
      "file": "workflows/03-resident-helper.yotta-workflow",
      "title": "常驻后台助手",
      "mode": "daemon"
    }
  ]
}
```

> 标记 `"mode": "daemon"` 的任务会自动归入中栏下方的 **常驻后台** 独立区域：不参与「全选」与顺序队列，平时闲时常驻运行；启动顺序队列或单项任务时自动让出控制权，队列完成后自动恢复运行。

> 即使不包含 `astralhub-pack.json`，直接把若干 `.ynp` 与 `.yotta-workflow` 打成普通 `.zip` 拖入也能自动导入，并在空白环境下以 ZIP 文件名自动创建游戏空间。

---

## 数据与日志目录

- **星枢控台地址**：`http://127.0.0.1:18768`（仅本机回环监听）
- **星枢配置与日志**：`%APPDATA%\app.astralhub.desktop\`
  - `hub-state.json`：游戏空间、任务队列、勾选与顺序
  - `engine.json`：Yotta 引擎路径与数据目录设置
  - `updater.json`：GitHub Release 更新源与镜像设置
  - `console.log` / `yotta.log`：控台与引擎运行日志
- **覆盖升级与卸载**：通过新版本安装包覆盖升级不会清空上述用户数据目录及 Yotta 工作流/插件数据。

---

## 从源码构建（Windows x64）

### 环境要求

- Go 1.24+
- Node.js + pnpm
- Rust（`x86_64-pc-windows-gnu`）+ MinGW-w64 + NSIS（或通过 `-ToolRoot` 指定工具链目录）
- 一份本地 Yotta 运行目录（含 `Yotta.exe`、`Yotta.CLI.exe`、`capture_wgc.dll`、`Yotta.ScriptWorker.exe`、`Yotta.WasmPluginRunner.exe` 等）

### 运行测试与打包

```powershell
# 运行单元测试与静态检查
go vet ./...
go test ./...

# 打包完整 Windows NSIS 安装包（自动暂存纯净 Yotta 运行环境与 Go Sidecar）
.\scripts\build-windows.ps1 -YottaSourceDir 'D:\Path\To\Yotta'
```

构建产物位于 `src-tauri\target\release\bundle\nsis\AstralHub_<version>_x64-setup.exe`。

### 发布新版本（GitHub Release）

1. 在 `release.config.json` 中确认默认仓库 `githubRepo`；
2. 同步更新 `src-tauri/tauri.conf.json` 与 `src-tauri/Cargo.toml` 中的版本号；
3. 执行 `scripts/build-windows.ps1` 生成新版安装包，并生成 `SHA256SUMS.txt`；
4. 在 GitHub 创建对应版本 Tag（如 `v1.0.1`）的 Release 并上传 `AstralHub_1.0.1_x64-setup.exe` 与 `SHA256SUMS.txt`，客户端即可自动检测并热更新。

---

## 许可与致谢

- 内嵌的底层引擎 [Yotta](https://github.com/yottaapp/yotta) 遵循其原始非商用许可协议（`yotta/LICENSE` 与 `yotta/THIRD_PARTY_NOTICES.txt`），仅供个人、学习与研究用途免费使用，禁止用于任何商业或盈利性分发。
