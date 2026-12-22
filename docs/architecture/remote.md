# 服务边界

提交事务完成后由服务进程负责执行。客户端断开只结束订阅。Bearer 令牌区分管理员和只读观察者。授权边界是整个实例，内部工作区由服务端预注册。HTTP 回环端口可经 SSH 转发。Remote.Watch 定时重连并携带最近成功处理的序号，重复事件将丢弃。详见 [HTTP 路由](../protocol/http.md)。

BRUS_GRANTS 为 JSON 数组，每项包含 Token、Workspaces、可选 Sessions 和 Observer。Token 至少 16 字符且不得重复。用受保护的服务配置注入实际令牌。

```json
[{"Token":"<replace-with-random-token>","Workspaces":["api"],"Sessions":["<session-id>"],"Observer":true}]
```

工作区列表非空。未指定 Sessions 时允许工作区内全部会话。指定 Sessions 时只允许交集，不能创建或分支会话。局部令牌不能创建默认允许写文件的会话。Observer 仅允许读取。会话范围限制的是会话记录访问，工作区文件对同一工作区内的 Agent 可见。需要文件隔离时使用不同根目录和实例。
