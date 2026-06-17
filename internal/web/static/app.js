const state = {
  sessionId: crypto.randomUUID(),
  lastWeather: null,
};

const weatherCard = document.querySelector("#weatherCard");
const cityForm = document.querySelector("#cityForm");
const cityInput = document.querySelector("#cityInput");
const locateBtn = document.querySelector("#locateBtn");
const messages = document.querySelector("#messages");
const chatForm = document.querySelector("#chatForm");
const messageInput = document.querySelector("#messageInput");
const resetBtn = document.querySelector("#resetBtn");
const modelName = document.querySelector("#modelName");

init();

async function init() {
  try {
    const cfg = await fetchJSON("/api/config");
    modelName.textContent = cfg.model || "deepseek-v4-flash";
  } catch {
    modelName.textContent = "deepseek-v4-flash";
  }

  addMessage("assistant", "你好，我可以播报实时天气，也能给穿衣、通勤、运动建议。输入城市或授权定位后开始。");
}

cityForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  const city = cityInput.value.trim();
  if (!city) return;
  await loadWeather(`/api/weather?city=${encodeURIComponent(city)}&locale=zh-CN`);
});

locateBtn.addEventListener("click", () => {
  if (!navigator.geolocation) {
    renderError("当前浏览器不支持定位，请输入城市。");
    return;
  }
  renderLoading("正在定位");
  navigator.geolocation.getCurrentPosition(
    async (pos) => {
      const { latitude, longitude } = pos.coords;
      await loadWeather(`/api/weather?lat=${latitude}&lon=${longitude}&locale=zh-CN`);
    },
    () => renderError("定位失败，请输入城市。"),
    { enableHighAccuracy: true, timeout: 8000 }
  );
});

chatForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  const text = messageInput.value.trim();
  if (!text) return;
  messageInput.value = "";
  addMessage("user", text);
  await streamChat(text);
});

resetBtn.addEventListener("click", async () => {
  await fetch("/api/session/reset", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ session_id: state.sessionId }),
  });
  state.sessionId = crypto.randomUUID();
  messages.innerHTML = "";
  addMessage("assistant", "会话已重置。你可以继续问天气。");
});

async function loadWeather(url) {
  renderLoading("正在查询天气");
  try {
    const report = await fetchJSON(url);
    state.lastWeather = report;
    renderWeather(report);
    const prompt = `请基于以下实时天气做一段简短中文播报，并给出1-2条建议：${JSON.stringify(report)}`;
    addMessage("user", "播报当前天气");
    await streamChat(prompt, true);
  } catch (error) {
    renderError(error.message || "天气查询失败");
  }
}

function renderWeather(report) {
  weatherCard.classList.remove("loading");
  weatherCard.innerHTML = `
    <div class="condition">${escapeHTML(report.condition || "未知天气")}</div>
    <div class="temp">${Math.round(report.temperature)}°</div>
    <div class="location">${escapeHTML(report.location || "当前位置")} · ${escapeHTML(report.observed_at || "")}</div>
    <div class="metrics">
      <span>体感 ${formatNumber(report.apparent_temperature)}°C</span>
      <span>湿度 ${report.relative_humidity ?? "--"}%</span>
      <span>风速 ${formatNumber(report.wind_speed)} km/h</span>
    </div>
  `;
}

function renderLoading(text) {
  weatherCard.innerHTML = `
    <div class="condition">${escapeHTML(text)}</div>
    <div class="temp">--°</div>
    <div class="location">请稍候</div>
    <div class="metrics"><span>体感 --°</span><span>湿度 --%</span><span>风速 -- km/h</span></div>
  `;
}

function renderError(text) {
  weatherCard.innerHTML = `
    <div class="condition">查询失败</div>
    <div class="temp">--°</div>
    <div class="location">${escapeHTML(text)}</div>
    <div class="metrics"><span>请检查城市名或稍后再试</span></div>
  `;
}

async function streamChat(message, hiddenUser = false) {
  const assistant = addMessage("assistant", "");
  try {
    const response = await fetch("/api/chat/stream", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ session_id: state.sessionId, message }),
    });
    if (!response.ok || !response.body) {
      throw new Error("对话请求失败");
    }

    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    let buffer = "";
    while (true) {
      const { value, done } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      const parts = buffer.split("\n\n");
      buffer = parts.pop() || "";
      for (const part of parts) {
        const line = part.split("\n").find((item) => item.startsWith("data: "));
        if (!line) continue;
        const event = JSON.parse(line.slice(6));
        if (event.type === "delta" || event.type === "message") {
          assistant.textContent += event.content || "";
        }
        if (event.type === "error") {
          assistant.classList.add("error");
          assistant.textContent = event.error || "对话失败";
        }
      }
      messages.scrollTop = messages.scrollHeight;
    }
    if (!assistant.textContent.trim()) {
      assistant.textContent = hiddenUser ? "天气数据已更新。" : "我没有收到有效回复。";
    }
  } catch (error) {
    assistant.classList.add("error");
    assistant.textContent = error.message || "对话失败";
  }
}

function addMessage(role, text) {
  const node = document.createElement("div");
  node.className = `message ${role}`;
  node.textContent = text;
  messages.appendChild(node);
  messages.scrollTop = messages.scrollHeight;
  return node;
}

async function fetchJSON(url) {
  const response = await fetch(url);
  const data = await response.json().catch(() => ({}));
  if (!response.ok) {
    throw new Error(data.error || `HTTP ${response.status}`);
  }
  return data;
}

function formatNumber(value) {
  if (value === null || value === undefined || Number.isNaN(Number(value))) {
    return "--";
  }
  return Number(value).toFixed(1);
}

function escapeHTML(value) {
  return String(value)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#039;");
}
