// 用量统计数据层。
// 当前为本地 mock，接口就绪后把下方函数替换为对 BFF/后端的请求即可，
// 页面只依赖这里返回的结构。

const DAY_MS = 24 * 60 * 60 * 1000;

// 范围键：近 3 天 / 近一周 / 近一月 / 自定义
const PRESET_RANGES = ["3d", "7d", "30d"];

// 粒度键：按天 / 按周 / 按月
const GRAN_OPTIONS = ["day", "week", "month"];

function hashSeed(str) {
  let h = 2166136261;
  for (let i = 0; i < str.length; i += 1) {
    h ^= str.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return h >>> 0;
}

// 确定性伪随机，同一日期结果稳定，避免每次进入页面数字跳动
function seededRandom(seed) {
  let s = seed;
  return () => {
    s = Math.imul(s ^ (s >>> 15), 1 | s);
    s = (s + Math.imul(s ^ (s >>> 7), 61 | s)) ^ s;
    return ((s ^ (s >>> 14)) >>> 0) / 4294967296;
  };
}

function pad(n) {
  return String(n).padStart(2, "0");
}

function dateKey(d) {
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

function formatLabel(d) {
  return `${d.getMonth() + 1}/${d.getDate()}`;
}

function addDays(base, offset) {
  const d = new Date(base.getTime());
  d.setDate(d.getDate() + offset);
  return d;
}

// 生成最近 days 天的每日用量（含今天），返回按时间正序的数组
function buildDaily(days) {
  const today = new Date();
  const list = [];
  for (let i = days - 1; i >= 0; i -= 1) {
    const d = addDays(today, -i);
    const key = dateKey(d);
    const rand = seededRandom(hashSeed(key));
    const prompt = Math.round(1200 + rand() * 6800);
    const completion = Math.round(300 + rand() * 1600);
    list.push({
      date: key,
      label: formatLabel(d),
      prompt,
      completion,
      total: prompt + completion
    });
  }
  return list;
}

function summarize(list) {
  return list.reduce(
    (acc, item) => ({
      prompt: acc.prompt + item.prompt,
      completion: acc.completion + item.completion,
      total: acc.total + item.total
    }),
    { prompt: 0, completion: 0, total: 0 }
  );
}

function rangeSlice(daily, range, customStart, customEnd) {
  if (range === "custom" && customStart && customEnd) {
    return daily.filter((item) => item.date >= customStart && item.date <= customEnd);
  }
  if (range === "3d" || range === "7d" || range === "30d") {
    const count = range === "3d" ? 3 : range === "7d" ? 7 : 30;
    return daily.slice(-count);
  }
  // all：截止目前的全部用量
  return daily;
}

// 按粒度把每日用量聚合成趋势项：day=每日，week=每 7 天一组，month=按月份
function aggregate(daily, gran) {
  if (gran === "week") {
    const groups = [];
    for (let i = daily.length - 1; i >= 0; ) {
      const slice = daily.slice(Math.max(0, i - 6), i + 1);
      groups.unshift(slice);
      i -= slice.length;
    }
    return groups.map((g) => {
      const sum = summarize(g);
      return { date: g[0].date, label: g[0].label, ...sum };
    });
  }
  if (gran === "month") {
    const map = new Map();
    daily.forEach((item) => {
      const month = item.date.slice(0, 7); // YYYY-MM
      if (!map.has(month)) {
        map.set(month, { date: month, label: item.date.slice(5, 7), prompt: 0, completion: 0, total: 0 });
      }
      const acc = map.get(month);
      acc.prompt += item.prompt;
      acc.completion += item.completion;
      acc.total += item.total;
    });
    return [...map.values()];
  }
  return daily;
}

// 今日用量 + 近 30 天累计
function getOverview() {
  const daily = buildDaily(120);
  const today = daily[daily.length - 1] || { prompt: 0, completion: 0, total: 0 };
  const total = summarize(daily);
  return { today, total };
}

// 累计总量：只受上方时间范围控制，默认截止目前
function getSummary(range, customStart, customEnd) {
  const daily = buildDaily(365);
  return summarize(rangeSlice(daily, range, customStart, customEnd));
}

// 趋势柱状图：只受粒度（天/周/月）控制，不受上方时间范围影响
function getTrend(gran) {
  const days = gran === "month" ? 365 : gran === "week" ? 84 : 30;
  const daily = buildDaily(days);
  const series = aggregate(daily, gran || "day");
  const maxTotal = series.reduce((m, item) => Math.max(m, item.total), 0);
  const bars = series.map((item) => ({
    ...item,
    heightPct: maxTotal > 0 ? Math.round((item.total / maxTotal) * 100) : 0
  }));
  return { bars };
}

module.exports = {
  PRESET_RANGES,
  GRAN_OPTIONS,
  getOverview,
  getSummary,
  getTrend
};
