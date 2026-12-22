# MyGo 原生界面

使用 github.com/egoist/mygo v0.11.1 的 ui.View、ListState、TextArea、Segmented、Shortcut、markdown.View 和 markdown.Stream。列表启用 FollowEnd。App.WhenReady 创建窗口，网络和存储在后台 goroutine 执行，Window.Update 把状态变更放回界面线程。切换会话时取消旧订阅并检查选择版本。

ui.NewTester 使用软件渲染检查明暗主题和布局。实际发布前须在目标桌面验证窗口、中文输入法和 GPU。
