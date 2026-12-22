# 模型

Provider.Stream 接收上下文、请求和文本回调。Result 带有最终消息、总 token 数和停止原因。Chat 按 SSE data 行消费，按 index 拼接工具参数，遇到异常截断返回错误。429 和服务端错误最多重试两次，已接收的流不在连接层重试。Fake 使用同一接口。
