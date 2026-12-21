# Brus — Pi Desktop

基于 **Pi SDK + Electron + React + Vite + Pane UI** 的本地桌面 Agent 工作区。界面源码来自 `@paneui/agent-workspace`，并已接入真实的 Pi 会话、模型、文件和终端能力。

## 已实现

- Pi SDK 在 Electron 主进程中运行，不暴露 Node.js 给 React 页面。
- 从当前用户的 Pi 配置读取可用模型和凭据。
- 每个聊天对应独立、持久化的 Pi 会话。
- 流式助手文本、工具执行状态、重试/压缩通知和停止生成。
- 通过 Projects 的 `+` 打开原生目录选择器，创建项目并导入其中的 Pi 历史会话。
- 安装后支持从系统文件夹右键菜单使用 Brus 打开，自动创建项目并恢复会话。
- Pi 工具在所选项目目录中运行。
- 工作区文件列表、文件预览，以及基于 node-pty + xterm.js 的真实交互终端。
- 支持 pi-emphasis 的 `[[Done]]`、`[[Failed]]` 等彩色 Badge、图标、同义词和详情文本。
- 明暗主题、聊天分栏、可调节面板和命令面板。
- 沉浸式窗口顶栏：适配 macOS 红绿灯，以及 Windows/Linux 原生窗口控件和应用菜单。

## 环境要求

- Node.js `>= 22.19`
- pnpm `12.x` 或 Bun
- 至少一个已配置凭据的 Pi 模型提供商

使用 Bun 安装：

```bash
bun install
```

或者使用 pnpm（无需全局安装）：

```bash
npx --yes pnpm@12.29.0 install
```

安装依赖时会自动下载 Electron 二进制；如二进制缺失，也可以手动执行该命令（已安装时会直接跳过）：

```bash
node node_modules/electron/install.js
```

然后启动开发环境：

```bash
bun run dev
# 使用 pnpm 时改为：npx --yes pnpm@12.29.0 dev
```

终端使用 `@lydell/node-pty` 提供的预编译二进制。在受支持的 Windows、macOS、Linux x64/arm64 环境中，无需为 `node-pty` 安装 Python、Visual Studio C++ 或其他原生编译工具链。

## Pi 凭据

Brus 使用独立的 `~/.brus/agent` 目录，包括 `auth.json`、`models.json`、设置、资源和会话。首次启动时，如果检测到 `~/.pi/agent`，可以选择复制迁移或全新开始；迁移不会修改原 Pi 数据。

可先用 Pi CLI 登录或配置提供商，再在首次启动时迁移：

```bash
./node_modules/.bin/pi
```

如果界面提示没有可用模型，请先在 Brus 目录中配置提供商凭据，再重启 Brus。应用不会把凭据发送到 renderer。

## 使用

1. 启动后默认打开当前项目目录。
2. 在 **Projects** 菜单选择 **Open project folder** 可添加其他目录。
3. 在模型选择器中选择已认证的模型，然后输入 prompt。
4. 使用输入框的停止按钮中止当前会话。
5. 右侧 dock 提供真实文件预览与本地终端。

可通过 `PI_WORKSPACE` 指定开发启动时的默认目录：

```bash
PI_WORKSPACE=/absolute/path/to/project pnpm dev
```

## 脚本

```bash
pnpm dev          # 启动 Electron + Vite 开发环境
pnpm rebuild:native # 检查并重建需要适配 Electron 的原生依赖
pnpm typecheck    # TypeScript 严格检查
pnpm build        # 构建 main / preload / renderer
pnpm start        # 预览生产构建
pnpm dist:dir     # 不生成安装包的本地打包检查
pnpm dist         # 生成当前平台的安装包
```

## 结构

```text
src/
  main/                 # Electron 主进程、Pi AgentController、工作区服务
  preload/              # contextBridge 类型化 IPC 白名单
  renderer/             # React + Pane UI 工作区
  shared/ipc.ts         # 主进程与 UI 共享的 IPC 类型和频道
electron.vite.config.ts # Electron 构建
vite.config.ts          # shadcn / 可选浏览器 UI 开发
components.json         # base-nova + @paneui registry
electron-builder.yml    # 桌面安装包配置
```

## 安全边界

Renderer 使用 `contextIsolation: true` 和 `nodeIntegration: false`，只暴露明确列出的 IPC 方法。文件读取限制在选中工作区内，并阻止目录穿越。终端会按当前操作系统用户权限执行输入的命令，因此只应在本地可信界面中使用。

Pi 的写文件与终端工具会实际修改或操作选中的工作区，不是模拟沙箱。

## 当前边界

- 系统文件夹关联在开发模式下不会注册；macOS 需安装打包后的 `.app`，Windows 使用 NSIS 安装包，Linux 由桌面环境读取 `inode/directory` 关联。
- 测试时可用 `BRUS_AGENT_DIR` 和 `BRUS_LEGACY_AGENT_DIR` 隔离迁移目录，避免接触真实用户数据。
- Pane UI 模板中的部分高级预览和统计组件尚未全部连接到 Pi 服务。
- 首次模型请求会消耗相应提供商的 API 额度或订阅用量。
