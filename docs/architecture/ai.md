# 模型

Provider.Stream 接收上下文、请求和文本回调。Result 带有最终消息、总 token 数和停止原因。Chat 按 SSE data 行消费，按 index 拼接工具参数，遇到异常截断返回错误。429 和服务端错误最多重试两次，已接收的流不在连接层重试。Fake 使用同一接口。

Responses 和 Anthropic 适配器使用独立的输入转换和终止事件校验。Responses 按完成事件的输出项收集函数调用，Anthropic 拼接工具 JSON 增量。Message.Images 接收媒体类型和 base64 数据。Progress 仅接收供应商公开返回的推理摘要。Usage 保存输入输出计数及可配置价格的估算费用。三种协议共用 HTTP 错误重试及取消，协议测试使用本地 HTTP 服务。
