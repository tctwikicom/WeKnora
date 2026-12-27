const { applyNavTitle, getLocale, getMessages } = require("../../utils/i18n");
const { getUsageBillDays, requireLogin } = require("../../utils/request");

// formatTokens 把 Token 数格式化为带千分位的字符串。
function formatTokens(n) {
  const num = Number(n);
  const value = Number.isFinite(num) ? Math.round(num) : 0;
  const sign = value < 0 ? "-" : "";
  const digits = String(Math.abs(value));
  return sign + digits.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
}

Page({
  data: {
    loading: true,
    failed: false,
    empty: false,
    days: [],
    // 文案
    todayLabel: "",
    unitLabel: "",
    emptyText: "",
    failedText: ""
  },

  onLoad() {
    const locale = getLocale();
    const m = getMessages(locale);
    this.setData({
      todayLabel: m.usageBillToday,
      unitLabel: m.usageBillUnit,
      emptyText: m.usageBillEmpty,
      failedText: m.usageBillLoadFailed
    });
    applyNavTitle("usageBillTitle", locale);
  },

  onShow() {
    const privacy = this.selectComponent("#privacyModal");
    if (privacy) {
      privacy.register();
    }
    if (!requireLogin()) {
      return;
    }
    this.loadDays();
  },

  // loadDays 拉取全部历史账单日期（新到旧），每张卡片展示当天总 Token。
  async loadDays() {
    this.setData({ loading: true, failed: false });
    try {
      const resp = await getUsageBillDays();
      const data = (resp && resp.data) || {};
      const today = data.today || "";
      // 当天用量为 0 的日期（含今天）不展示，只保留有实际消耗的账单。
      const list = (Array.isArray(data.days) ? data.days : []).filter(
        (item) => Number(item && item.total_tokens) > 0
      );
      const days = list.map((item) => {
        const date = item.date || "";
        const isToday = Boolean(date) && date === today;
        return {
          date,
          dateLabel: isToday ? this.data.todayLabel : date,
          isToday,
          tokensText: formatTokens(item.total_tokens)
        };
      });
      this.setData({
        loading: false,
        empty: days.length === 0,
        days
      });
    } catch (error) {
      this.setData({ loading: false, failed: true, empty: false, days: [] });
    }
  },

  // openDay 点击某天后再请求当天明细页。
  openDay(event) {
    const date = event.currentTarget.dataset.date;
    if (!date) {
      return;
    }
    wx.navigateTo({
      url: `/pages/usage-bill-detail/usage-bill-detail?date=${encodeURIComponent(date)}`
    });
  }
});
