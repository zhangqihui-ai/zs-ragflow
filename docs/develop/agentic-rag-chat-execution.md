# ZS-RAG Agentic 问答技术分享

**案例**　「赵云都做过什么牛逼的事情」

**范围**　站内聊天的 Go Agentic RAG，以及外部 OpenAI 兼容接口的输出差异。源码以当前工作区为准，基准提交为 `12710c4c7`。案例来自用户复制的聊天文本，包含页面状态、过程文字和最终回答。案例没有附带服务端工具事件或原始 `reference.chunks`，因此只能核实部分执行事实。

## 1. 用一次问答讲清楚 Agentic

普通知识库问答按服务端预设的检索和生成流程运行。Agentic 则把当前问题、历史消息、系统提示词和可用工具交给模型。模型可以根据检索结果改写查询、收窄到某份文档、读命中附近的原文，再组织带引文的答案。**模型提出工具名和参数，Go 后端校验并执行工具。** 工具结果回到模型的下一轮上下文，用户可以看到一轮问答包含多次模型请求和多次检索。 [聊天路由](../../internal/service/chat_pipeline.go#L268) · [ReAct Agent 配置](../../internal/agentic_rag/agent.go#L487)

| 从这次问答看到什么 | 能确认到什么程度 |
|---|---|
| 首行「正在查找原文措辞」 | 这是 `grep_chunks` 在完成参数和范围检查后、调用搜索服务前发出的状态。可以确认它走到了执行入口。成功、命中数、正则实参仍需查工具结果。 |
| 过程文字提到同时用 grep、BM25，以及用 `todo_write` | 这些是模型生成的计划。并行能力确实存在，是否实际执行要用 `tool_call_id` 与结果事件核实。 |
| 过程文字提到多份重复文档、原文锚点和 `list_chunks` | 可以用来讲解为何要聚焦文档、如何从定位过渡到精读。具体选择了哪份文档、读取了哪些锚点、是否补取邻块，需要原始工具事件。 |
| 长坂坡、截江夺阿斗、汉水、凤鸣山等带编号出现在最终回答 | 可以确认用户看到了带编号的回答。复制文本中的 `[16]` 等是显示层线索，实际对应的切片应从同一条回复的引用载荷反查。 |
| 有的事迹由多条引文支撑 | 多个分块可以分担不同证据。比如长坂可分别查护阿斗、冲阵和突围；凤鸣山要区分被刺死、射死、生擒和中枪落马。仅凭这份复制文本无法逐条审定原文与陈述是否相符。 |

此次文档把长篇过程文字归纳为检索、精读和证据组织三个动作。分享时可以把问题里的口语表达解释为「找有原文支撑的代表性事迹」，把《三国演义》明确为叙述口径。诸如穰山一段是否被省略及原因，只能从模型文字看到它自称作过这样的取舍。最终回答还有「他被文丑追杀的公孙瓒时出场」这类语言问题，引用处理本身不会修正文句。 [默认模板的证据与输出规则](../../conf/agentic_rag.yaml#L19) · [工具进度事件](../../internal/agentic_rag/tool_grep_chunks.go#L187)

## 2. 从网页请求进入 Go Agent

1. **浏览器发起聊天。** 站内聊天取当前助手 ID、会话 ID、本轮问题和附件，调用 `POST /api/v1/chat/completions`，随请求发送 `reasoning`、联网选择和模型参数。前端通过 Fetch 读取 SSE。 [前端发消息](../../web/src/pages/next-chats/hooks/use-send-chat-message.ts#L102) · [SSE 请求及解析](../../web/src/services/chat-completion-stream.ts#L42)
2. **会话服务组织上下文。** Handler 解析请求并调用会话服务。服务带上相应会话的历史和当前问题，进入 `ChatPipelineService.AsyncChat`。一轮 Agent 内部工具消息使用请求内的 ADK 会话管理，和应用侧持久化的站内会话消息属于不同层。 [Handler](../../internal/handler/chat_session.go#L183) · [会话服务](../../internal/service/chat_session.go#L1149) · [ADK 会话](../../internal/agentic_rag/run_session.go#L93)
3. **选择执行分支。** 绑定知识库且选择 Agentic 时进入 `agenticRag`。普通调用可通过推理级别选择 Agentic（值 `5`），也可用字符串 `agent_mode` 指定模板，请求未给推理级别时读取助手配置。模型参数 `thinking` 控制上游模型的推理设置，是另一项配置。 [分发逻辑](../../internal/service/chat_pipeline.go#L268) · [模板解析](../../internal/service/agentic_pipeline.go#L48)
4. **装配模板和模型。** 内置模板 ID 为 `smart-reasoning`，YAML 中温度为 `0.5`。可通过 `AGENTIC_RAG_CONFIG` 指定模板文件，文件变动后可重新加载。助手的 `prompt_config.agentic_rag` 支持覆盖提示词和工具清单。聊天主模型取助手配置，缺省时解析租户默认模型，并追加可解析的备用模型。探索与备用合成使用同一组模型候选；包含图像输入时只保留有视觉能力的候选。 [模型装配](../../internal/service/agentic_pipeline.go#L211) · [模型链](../../internal/service/agentic_pipeline.go#L486) · [覆盖校验](../../internal/agentic_rag/override.go#L64)
5. **建立边界和计量。** 每轮创建证据表和 Token 用量统计，将绑定数据集、元数据筛出的文档范围以及调用身份带进检索。文档范围为 `nil` 时可以在已允许的数据集内查找，显式空范围代表没有候选文档。支持范围参数的工具还会验证模型传来的数据集和文档。 [请求上下文](../../internal/service/agentic_pipeline.go#L108) · [范围校验](../../internal/agentic_rag/helper.go#L100)

## 3. 两条执行路径

```mermaid
flowchart TD
    Q["用户问题与会话历史"] --> C["AsyncChat 选择 Agentic"]
    C --> S["装配模板、模型、工具和数据权限"]
    S --> P{"编译断言可直接回答？"}
    P -->|"候选通过校验"| F["确定本轮答案"]
    P -->|"跳过、无证据或候选未通过"| M["模型读取问题和已有证据"]
    M -->|"发出 tool_calls"| T["Go 执行工具并回填结果"]
    T --> M
    M -->|"产生答案或探索结束"| R["选择探索答案、恢复或备用合成"]
    R --> F
    F --> E["解析引文、回查原文、去重和重编号"]
    E --> O["SSE 终态和引用数据"]
```

### 3.1 编译断言直答

编译阶段生成的 claim（断言）可携带事实陈述、原文摘录和来源分块。运行时在普通工具装配路径先尝试预取编译证据。只在找到候选后请求模型判断是否可答并生成答案，再检查引用，以及涉及推导时是否提供至少两个不同的证据句柄。随后用模型核对证据支持度。拒答、调用失败或验证明确不支持会转入 ReAct。当前实现对验证输出无法解析的情况记告警并允许候选通过。此分支成功时可以没有 ReAct 工具调用。显式传入工具或使用严格工具清单时跳过预取分支。 [预取及分支](../../internal/agentic_rag/agent.go#L394) · [候选生成与核验](../../internal/agentic_rag/agent.go#L1194) · [编译证据召回](../../internal/agentic_rag/compiled_evidence.go#L607)

### 3.2 ReAct 逐步探索

```mermaid
sequenceDiagram
    participant B as 浏览器
    participant A as Go 聊天服务与 ADK
    participant M as 上游模型
    participant D as 知识库检索与原文服务
    B->>A: 问题、会话 ID、Agentic 模式
    A->>M: 模板、历史、问题、工具 Schema
    M-->>A: 工具名、JSON 参数、调用 ID
    A->>D: 执行 grep_chunks
    A-->>B: 首次检索状态及已缓存的过程增量
    D-->>A: 命中摘要、doc_id、chunk_id、ref
    A->>M: 附上同一调用 ID 的工具响应
    M-->>A: 可继续定位或提交 list_chunks
    A->>D: 按 doc_id 和锚点查原文
    D-->>A: 原文分块及 ref
    A->>M: 附上精读结果
    M-->>A: 综合回答及证据句柄
    A-->>B: 已处理引用的最终答案、原文引用、用量
```

上图用赵云案例示意一次可能的消息往返，精读请求及多轮检索的精确时序仍需查实际工具事件。

- **模型怎么选工具。** 当前 `Run` 直接用 `in.Model` 和已装配工具创建 Eino ADK Agent。后端要求绑定数据集时至少有一个语料定位工具，当前循环没有固定的 BM25 首次检索门槛。模板要求依证据回答，并说明各工具的适用场景。 [工具校验与 Agent 装配](../../internal/agentic_rag/agent.go#L386) · [模板](../../conf/agentic_rag.yaml#L19)
- **工具怎么执行。** 模型返回 `tool_calls`，ADK 的 ToolsNode 调用对应工具。工具结果使用调用 ID 回填。同一个模型响应可以包含多个并行执行的调用。参数错误、工具执行错误或未注册工具通常以工具结果返回给模型，让它选择改参数或换检索方式。 [并发与未知工具处理](../../internal/agentic_rag/agent.go#L487) · [工具错误封装](../../internal/agentic_rag/helper.go#L87)
- **怎么停。** 默认最多 120 次迭代，默认探索预算为 500,000 Token，服务层运行上下文为 15 分钟。迭代和 Token 可用 `RAGFLOW_AGENTIC_MAX_ITERATIONS`、`RAGFLOW_AGENTIC_TOKEN_BUDGET` 调整。这是整轮资源边界；上游模型单次请求仍有自己的上下文限制。对瞬时上游故障有重试和候选模型切换。 [迭代与重试](../../internal/agentic_rag/agent.go#L125) · [运行预算](../../internal/service/agentic_pipeline.go#L37)

## 4. 工具清单与赵云案例里的用法

默认模板显式列出 8 个工具。运行时装配工具会看模板、助手级覆盖、编译产物和联网功能。图谱工具可因绑定知识库存在编译产物而自动加入，实际调用还要检查所需的图谱数据。显式注入工具或采用严格清单会跳过编译工具自动加入。 `web_search` 由联网配置独立注入。下面的参数为常用子集，各工具的 Schema 定义了必填项和上限。 [工具注册](../../internal/agentic_rag/config.go#L76) · [默认清单](../../conf/agentic_rag.yaml#L9) · [编译工具装配](../../internal/agentic_rag/compiled_knowledge.go#L66)

| 工具 | 何时可用 | 输入、输出和用途 |
|---|---|---|
| `grep_chunks` | 默认 | 以 `query` 正则及 `intent` 找精确措辞，可收窄范围。返回匹配片段及锚点。例如正则 `赵云&#124;赵子龙` 可以匹配两种称呼。 [源码](../../internal/agentic_rag/tool_grep_chunks.go#L128) |
| `search_bm25_chunks` | 默认 | `queries`、`top_n`、`intent` 等。按关键词排序，可把「长坂坡 阿斗」与「汉水 黄忠」拆成不同检索意图。 [源码](../../internal/agentic_rag/tool_search_bm25_chunks.go#L47) |
| `search_semantic_chunks` | 默认 | `queries`、`top_n`、相似度阈值等。纯向量召回，用于问题与原文用词不同的场景，例如「护送幼主撤离」。 [源码](../../internal/agentic_rag/tool_search_semantic_chunks.go#L48) |
| `search_chunks` | 可选 | 关键词与向量混合召回，支持配置关键词权重和相似度阈值。 [源码](../../internal/agentic_rag/tool_search_chunks.go#L52) |
| `search_metadata` | 默认 | 用 `filters`（字段、操作符、值）和逻辑组合筛文档，返回 `doc_ids` 供下一轮定位。 [源码](../../internal/agentic_rag/tool_search_metadata.go#L74) |
| `list_chunks` | 默认 | 传一个 `doc_id`、锚点 ID 数组 `anchor_chunk_ids` 和可选 `number_neighbors`，按顺序读目标块及其邻块。 [源码](../../internal/agentic_rag/tool_list_chunks.go#L168) |
| `graph_explore` | 按产物注入或显式启用 | 按实体名称或别名查直接关联（`neighbors`）、计数（`count`）、有限跳数路径（`path`）、共同邻居（`common`）。只有完整查询才给出总数。`explore` 根据检索词返回有限子图。 [源码](../../internal/agentic_rag/tool_graph_explore.go) |
| `graph_doc_outline` | 按产物注入或显式启用 | 用 `doc_ids` 或 `query` 获取目标文档的图谱骨架。 [源码](../../internal/agentic_rag/tool_doc_outline.go#L123) |
| `navigate_tree` | 可选 | 按查询找编译导航树里的文档及简要提纲。 [源码](../../internal/agentic_rag/tool_navigate_tree.go#L37) |
| `navigate_structure` | 可选 | 用查询和文档 ID 深入编译结构，返回相关提纲或断言与原文指针。 [源码](../../internal/agentic_rag/tool_navigate_structure.go#L50) |
| `think` | 默认 | 接收模型主动提交的结构化规划或复盘。 [源码](../../internal/agentic_rag/tool_think.go#L70) |
| `todo_write` | 默认 | 接收步骤列表及状态，可用于多轮检索的计划。 [源码](../../internal/agentic_rag/tool_todo_write.go#L117) |
| `run_javascript` | 默认 | 在 Goja 隔离环境中处理已取得的数据或计算数值，通过 `console.log` 返回，受执行时间和输出约束。 [源码](../../internal/agentic_rag/tool_run_javascript.go#L111) |
| `web_search` | 配置联网且有可用提供商时注入 | 用 `queries` 查询公开网页，返回 URL、摘要及引用句柄。 [源码](../../internal/agentic_rag/tool_web_search.go#L169) |

### 从搜索片段到可查证的原文

定位工具输出片段和来源信息，给模型判断「去哪里读」。精读工具一次读一份文档，模板要求传 1–20 个已定位的锚点。邻块参数为 0 只读取锚点，设为 N 时会读每个锚点前后各 N 块并合并重叠窗口。如果锚点已有编译断言，默认可直接返回断言，有的锚点也会照常返回原文。断言信息不足时，传 `raw: true` 可绕过这道断言优先判断。类似「长坂坡冲阵」的信息可能跨越多个连续切片，读取邻块有助于核实糜夫人托孤与冲阵突围的先后顺序。存在证据筛选配置时，定位和精读的输出还可能经过相关性判断；决策模型按会话覆盖及租户配置解析，与主聊天模型的职责不同。 [精读工具协议](../../internal/agentic_rag/tool_list_chunks.go#L40) · [片段过滤](../../internal/agentic_rag/decision_filter.go#L476) · [决策模型选择](../../internal/agentic_rag/decision_config.go#L99)

下面是可放进分享幻灯片的**示意调用**。尖括号中的占位值应来自同一轮定位结果。

```json
{
  "doc_id": "<《三国演义》的 doc_id>",
  "anchor_chunk_ids": ["<长坂命中分块的 chunk_id>"],
  "number_neighbors": 1,
  "raw": true,
  "intent": "查证赵云抱阿斗突围的经过，核对叙述顺序"
}
```

## 5. 页面「思考完成」与流式事件

1. **最开始。** Agent 接上 `retrievalProgress`，首次检索真正进入执行前，将已生成的过程增量暂存在请求内。第一次调用 `reportRetrievalStart` 时先发真实状态，再释放缓存。该状态只发一次。若探索结束时没有触发检索状态，仍可释放已缓存的文字。首次显示取决于工具实际抵达的位置，待检索的模型请求仍可能先花一段时间。 [缓存与释放](../../internal/agentic_rag/retrieval_progress.go#L24) · [退出时释放](../../internal/agentic_rag/agent.go#L573)
2. **探索过程中。** `consumeAgentEvents` 读取 Eino 的输出和工具事件。对助手消息，模型过程增量与探索中的正文草稿都走思考通道。流式工具参数按调用序号合并。对工具响应，服务用调用 ID 关联结果，并收集诊断和备用合成所需的有限证据文本。因此，即使过程区里提前出现一版像成品的列表，仍是探索输出。 [事件消费](../../internal/agentic_rag/agent.go#L697) · [流式消息合并](../../internal/agentic_rag/agent.go#L869)
3. **探索结束。** 正常取模型的探索答案；若为空或异常，先尝试找本轮已有的助手正文，并排除传入的历史消息。仍无有效答案时，用问题、已有草稿和已收集证据进行备用合成，合成有独立时间限制，失败时返回错误。 [恢复和合成](../../internal/agentic_rag/agent.go#L587) · [合成实现](../../internal/agentic_rag/agent.go#L1318)
4. **发给页面。** 中间结果带 `start_to_think`、`end_to_think` 等信号；引用处理后的结果作为权威终态发出并用于会话收尾。正文的生成可能是上游流式的，但这里的交付正文在探索确定后才发出，最终消息同时带引用、耗时、Token 用量。 [结果发出](../../internal/service/agentic_pipeline.go#L263) · [会话流与持久化](../../internal/service/chat_session.go#L1353) · [前端流处理](../../web/src/pages/next-chats/chat-stream/run-stream.ts#L32) · [思考区间拼装](../../web/src/utils/chat.ts#L110)

## 6. 引用是怎样从模型上下文到页面的

| 标识 | 作用 |
|---|---|
| `doc_id` | 一份来源文档的标识。 |
| `chunk_id` | 索引中某个分块的标识，用于精读、回查原文。 |
| 工具结果的 `ref` | 证据注册表为本轮证据分配的句柄。默认模板要求模型写成 `[ID:n]`，其中 `n` 取工具结果的 `ref`。 |
| 最终消息内部的 `[ID:i]` | 后端对实际可发布的证据重编号后的零基位置。 |
| 用户看到的 `[1]`、`[2]` 等 | 站内按首次出现排列的显示号。查来源时按标记解析到的 key 读取 `reference.chunks`，页面展示号仅用于阅读。外部 API 则直接输出一基制数字标记。 |

[证据注册表](../../internal/agentic_rag/evidence_registry.go#L47) · [后端引用组装](../../internal/service/agentic_reference.go#L111) · [前端解析与显示编号](../../web/src/utils/citation-utils.ts#L103)

引用开启后，后端先整理引用格式，用本轮证据表解析引用，或者从可识别的分块标识回查；库内原文查询受租户和知识库范围约束。按首次引用的顺序取可解析的原文。符合条件时，同一文件名、原文完全相同的文本分块会折叠，并同步改写正文编号。结果随 `reference.chunks` 和 `doc_aggs` 返回。举例：模型先引工具句柄 18，再引工具句柄 3，且两者都能查到时，可以重排为内部 `[ID:0][ID:1]`，用户看到 `[1][2]`。这是编号转换示例，与案例中的实际切片映射无关。 [引用解析与去重](../../internal/service/agentic_reference.go#L111)

**有证据但正文没有可用引文时**，服务可尝试一次短时引文修复。它从回答拆出待引用陈述、从证据表取候选原文，让模型提交陈述与来源的匹配及摘录；服务再核验摘录确实出现在来源文本内。这一步只做引用补位，摘录存在也不能自动证明句中每项细节都成立。比如一条引文证明「赵云救出黄忠」，仍需单独核对它是否同时证明「三千军」或「救出张著」。关闭引用时，服务会抑制引用标记与引用载荷。 [修复触发条件](../../internal/service/agentic_pipeline.go#L352) · [修复与摘录核验](../../internal/service/agentic_citation_repair.go#L150)

## 7. 站内、分享和外部接口如何对应

| 调用方 | 请求与响应 |
|---|---|
| 站内聊天 | `POST /api/v1/chat/completions`。携带站内会话标识，使用自己的 SSE 契约处理过程、最终答案和引用，服务保存会话消息。 |
| 按助手名称的 OpenAI 兼容调用 | `POST /api/v1/openai/chat/completions`，请求的 `model` 为模型目录公布的助手标识，携带本次 `messages` 历史。该端点按请求处理消息，不写入站内会话列表；同一个助手被多路请求并发调用时，分别使用各自提交的历史和本轮证据表。检索模式和引用开关取助手设置。 |
| 外部 `stream: true` | 开启「返回思考过程」时，通过 `choices[].delta.reasoning_content` 发送过程增量。正文一次写入 `choices[].delta.content`；启用引用时，终止块还有 `delta.reference` 和 `delta.final_content`。消费端可读结构化引用，若同时读到 `final_content`，应当用它校准正文，避免重复追加。 |
| 外部 `stream: false` | 等待整个请求结束，正文在 `choices[].message.content`，开启过程返回时可附 `choices[].message.reasoning_content`。 |
| 外部引用原文 | 助手允许引用且分享项「展示引文」开启时，在正文尾部追加一份「引用原文」。只追加正文实际使用的编号，每个编号一次，正文引用对应的完整分块。配置公开基址 `RAGFLOW_PUBLIC_BASE_URL` 并且引用有足够定位数据时可附切片链接。 |

对按名称调用，源码中未存储分享选项时默认开启「展示引文」和「返回思考过程」。引文仍取决于助手的引用开关和本轮证据，外部兼容端点也有独立的鉴权和助手解析。 [路由](../../internal/router/router.go#L150) · [模型目录](../../internal/service/openai_chat_catalog.go#L26) · [分享选项](../../internal/service/openai_chat.go#L94) · [引用附录](../../internal/service/openai_chat.go#L885) · [外部 SSE](../../internal/service/openai_chat.go#L1136)

## 8. 如何在演示时用日志还原一次问答

| 要确认的问题 | 查看位置或日志 |
|---|---|
| 本轮走了 Agentic 还是普通聊天？ | 从 `AsyncChat` 的分发信息核对模式、是否指定 Agentic、知识库是否已绑定。 |
| 是直接用编译断言，还是用了 ReAct？ | 查 `agentic_rag: answered from compiled claims` 和回退日志。进入 ReAct 后，可查 `agentic_rag: configured runtime tools` 了解模型实际能用的工具。 |
| 首次定位到底跑了什么？ | 以工具开始事件和后端日志为准。查 `agentic_rag: tool call`、`agentic_rag: tool result`，用 `tool_call_id` 关联。流式调用要等增量合并后才能看到完整参数，计数、工具执行与结果事件比页面过程文字更适合还原时序。 |
| 为什么少了某段原文？ | 查工具参数中的 `doc_scope`、`dataset_ids`、`top_n`、精读锚点和邻块，再核对过滤、召回和来源文件。 |
| 为什么回答没引文或点开内容不符？ | 取同一轮 SSE 终态的 `answer` 与 `reference.chunks`。对照 `agentic citations built` 中证据注册、解析和发布数量；若进了备用修复，再查 `agentic citation repair` 的结果。 |
| 哪个阶段耗时或费 Token？ | 查 `agentic turn done` 或 `agentic turn failed`，对照工具调用数、错误数、耗时和分阶段用量（例如 `claims`、`explore`、`synth`、`citation_repair`）。 |

工具参数和结果日志可能包含库内文档内容。对同事演示可以截取调用名、已脱敏的参数、命中数和少量已确认可分享的原文。赵云案例可以选长坂坡一个事件，按「定位命中 → 精读原文 → 模型证据句柄 → 最终引文 → 打开原文」串起来。这样即使现场模型更换了检索顺序，也能用实际日志讲清它是怎么得到答案的。 [事件日志](../../internal/agentic_rag/agent.go#L697) · [引文日志](../../internal/service/agentic_reference.go#L216) · [总用量](../../internal/service/agentic_pipeline.go#L425)
