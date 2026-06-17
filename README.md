# Eino Weather Agent

一个基于 CloudWeGo Eino ADK 的智能天气播报 Agent。后端使用 DeepSeek OpenAI-compatible 接口，默认模型为 `deepseek-v4-flash`；前端展示当地天气并支持连续对话。

## 功能

- 当地天气卡片：温度、体感、湿度、风速、天气状态和更新时间。
- 城市或经纬度查询：浏览器定位优先，也支持手动输入城市。
- Eino Agent 对话：通过 Eino `ChatModelAgent` 注册天气查询工具，模型可按需调用工具生成播报。
- SSE 流式输出：聊天回复逐字显示。

## 运行

```bash
cp .env.example .env
# 编辑 .env，填入 DEEPSEEK_API_KEY
export $(grep -v '^#' .env | xargs)
go mod download
go run ./cmd/server
```

浏览器打开 [http://localhost:8080](http://localhost:8080)。

## 环境变量

- `DEEPSEEK_API_KEY`：DeepSeek API key，必填。
- `DEEPSEEK_MODEL`：默认 `deepseek-v4-flash`。
- `DEEPSEEK_BASE_URL`：默认 `https://api.deepseek.com`。
- `APP_ADDR`：默认 `:8080`。

## 说明

天气数据来自 Open-Meteo 免费接口。城市地理编码使用 Open-Meteo Geocoding API；浏览器定位仅在用户授权后使用。
