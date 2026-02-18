# Toylang / Stone CLI

Toylang 是一个轻量的 Stone 脚本解释器 + CLI，内置 AI 能力（检索、总结、关系图谱）并且支持简单 JIT。工作区包含核心脚本运行时、CLI 入口以及一些演示文档/素材。

## 主要特性
- Stone 运行时：解释执行脚本，支持可选 JIT（`--jit`）和内建函数扩展。
- AI 内建：`ai.ask`（Chat + tools）、`ai.askLocal`（本地检索+Chat）、`ai.summary`、`ai.index.*`（解析/分块/向量化）、`ai.graph.*`（关系抽取与筛选）、`ai.show`（启动本地 Web 视图）。
- 多源解析：PDF / 网页 / Markdown，按可配置 chunk 策略切分，支持 OpenAI embedding、向量检索与降级关键词检索。
- 关系图谱：基于本地索引与 NER/LLM 抽取实体关系，可用提示词进行过滤。
- 本地视图：`ai.show()` 启动 axum Web UI，浏览/编辑 SQLite 中的 chunks 和 edges。

## 仓库结构
- `cli/`：CLI 入口，`src/bin/cli.rs` 为主可执行，`src/buildins/ai_ext.rs` 为 AI 扩展实现。
- `crates/stone`：Stone 脚本核心（解析、运行时、JIT 等）。
- `crates/stone-bytecode`：字节码与 JIT 相关代码。
- `doc/`：设计与流程文档（如 `pdf_openai_embedding.md`、`chunk.md`、`view.md`）。
- `main/`, `examples/`: 额外演示或支持文件。

## 环境依赖
- Rust stable toolchain。
- OpenAI 相关：`OPENAI_API_KEY`（必需）、`OPENAI_MODEL`（可选，默认 `gpt-4o`）、`OPENAI_BASE_URL`（可选，兼容自建网关）、`OPENAI_EMBED_MODEL`（可选，默认 `text-embedding-3-small`）。

## 快速开始
```bash
# 1) 拉取依赖
cargo fetch

# 2) 运行脚本文件或内联代码
cargo run -p cli --bin cli -- "ai.ask(\"You are a helper\", \"Hello\", [])"
cargo run -p cli --bin cli -- ./examples/hello.stone

# 3) 启用 JIT（若想验证 JIT 流程）
cargo run -p cli --bin cli -- --jit "./examples/hello.stone"
```

### 本地检索 + QA（最小示例）
```stone
ai.index.build("demo", ["./doc/llvm.pdf"], {
  "chunk_size": 400, "overlap": 100, "embed": true
});
var ans = ai.askLocal(
  "You are concise.",
  "What is llvm?",
  null,
  { "index_dir": "demo", "max_chunks": 8 }
);
return ans;
```

### 关系图谱示例（与测试一致）
```stone
ai.index.build("graph-main", ["./doc/llvm.pdf"], {
  "chunk_size": 400, "overlap": 100, "merge_sim": 0.5,
  "model": "text-embedding-3-small", "batch_size": 4, "rate_limit_ms": 150
});
var params = { subjects: ["llvm"], relations: ["llvm 学习资源"], objects: ["*"] };
var gopts  = { min_confidence: "0.1", ai_check: "保留 llvm 学习资源", max_chunks: 64 };
var res = ai.graph.run("graph-main", params, gopts);
var filtered = ai.graph.filter(res, "保留 llvm 学习资源");
return filtered;
```

### 查看本地索引
```stone
ai.show(); // 启动本地 Web UI（axum），终端可 Ctrl+C 退出
```

## 测试
- 多数 AI 相关测试位于 `cli/src/tests/ai_ext.rs`，需要 `OPENAI_API_KEY`。无 Key 时测试会跳过。
- 可按需运行：`cargo test -p cli -- --nocapture ai_ask_basic_script`

## 参考文档
- `doc/pdf_openai_embedding.md`：解析 + embedding 方案。
- `doc/chunk.md`：chunk 合并/切分算法。
- `doc/view.md`：Web 视图设计。

## 小贴士
- `ai.*` 内建会在用户目录创建/读取索引（默认 `~/.toylang-index`）；可通过 `index_dir`/`OPENAI_*` 进行定制。

## Stone 语法速览（所有已支持“字面量”/表达式形态）
- 基础值：整数（`42`）、字符串（双引号，支持转义）、JSON 字面量（内联对象/数组，对应 `JsonLiteral`）、`null`。
- 标识符与变量：`name`，`var x = expr;`；可选类型标注：`var x: Type = expr;`。
- 复合结构：数组字面量 `[a, b, c]`；下标访问/赋值 `arr[i]`；属性访问 `obj.field`。
- 运算符（从高到低）：幂 `**`；一元 `-`、`!`；乘除取余 `* / // %`；加减 `+ -`；移位 `<< >>`；按位 `& ^ |`；比较 `== != < > <= >=`；逻辑 `&& ||`；赋值 `=`（右结合）。括号可分组。
- 表达式/调用：函数调用 `f(a, b)`；方法链 `obj.method(args)`（支持链式 `a.b().c()`，内部为 `ChainCall`）；匿名函数 `func(a, b) { ... }`。
- 声明与返回：具名函数 `def name(a, b): Ret { ... }`，可选返回类型；`return expr;` / `return;`。
- 控制流：块 `{ ... }` 作为语句/表达式；`if (cond) { ... } else { ... }`；`while (cond) { ... }`；`for (init; cond; post) { ... }`。
- 动态对象：`Obj.new()` 生成可变属性包；点访问/赋值可自由增删属性，嵌套路径自动补空对象（根变量需先存在，如 `global` 或 `var o = Obj.new()`)；函数可作为字段模拟方法并通过 `obj.method()` 调用；`Obj.keys`/`Obj.get`/`Obj.has` 提供遍历与安全访问。

### 动态对象与闭包（无类/无静态类型）
- 无类/继承语法：解析器和运行时均未实现 `class`/`extends`，数据建模依赖动态对象 + 闭包。
- 动态类型：类型标注可写但不会做静态检查，所有值在运行时携带类型标签。
- 示例：用闭包持有动态对象实现“匿名动态类型”  
  ```stone
  var state = Obj.new();
  state.count = 0;
  var inc = func() { state.count = state.count + 1; return state.count; };
  inc(); // 1
  state.label = "counter"; // 随时新增属性
  ```
  引用同一对象的闭包会看到最新写入。
