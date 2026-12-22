# MyGo 原生界面

使用 github.com/egoist/mygo v0.11.1 的 ui.View、ListState、TextArea、Segmented、Shortcut、markdown.View 和 markdown.Stream。列表启用 FollowEnd。App.WhenReady 创建窗口，网络和存储在后台 goroutine 执行，Window.Update 把状态变更放回界面线程。切换会话时取消旧订阅并检查选择版本。

ui.NewTester 使用软件渲染检查明暗主题和布局。实际发布前须在目标桌面验证窗口、中文输入法和 GPU。

侧栏的服务器配置从 BRUS_SERVERS 读取。按名称选择 Client，切换后丢弃过期事件并重建订阅。主题选择 Auto、Light、Dark。审批文件变更时以 editor.DiffView 显示当前提案，Source 使用只读 editor.View。任务栏提供子会话入口、文件路径和用量。长历史按需向前分页。原生窗口可使用 brus-desktop -smoke 启动并在两秒后退出。

TestReviewEndToEnd 运行实际 MyGo 视图，在本地直连和 HTTP/SSE 两种模式下点击发送、检查原文和提案、点击批准，再核对中文文件内容与会话历史。测试使用独立的临时 SQLite 文件，只把窗口调度替换成可控的测试队列。
