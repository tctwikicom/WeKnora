const { applyNavTitle, getLocale, getMessages } = require("../../utils/i18n");
const { getUsageBill, requireLogin } = require("../../utils/request");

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
    rows: [],
    date: "",
    // 文案
    timeLabel: "",
    tokensLabel: "",
    otherLabel: "",
    emptyText: "",
    failedText: ""
  },

  onLoad(options = {}) {
    const locale = getLocale();
    const m = getMessages(locale);
    const date = decodeURIComponent(options.date || "");
    this.setData({
      date,
      timeLabel: m.usageBillTime,
      tokensLabel: m.usageBillTokens,
      otherLabel: m.usageBillOther,
      emptyText: m.usageBillDayEmpty,
      failedText: m.usageBillLoadFailed
    });
    if (date) {
      // 直接用账单日期作标题，进入后一眼知道在看哪一天。
      try {
        wx.setNavigationBarTitle({ title: date });
      } catch (error) {
        // ignore when called outside page context
      }
    } else {
      applyNavTitle("usageBillDetailTitle", locale);
    }
  },

  onShow() {
    const privacy = this.selectComponent("#privacyModal");
    if (privacy) {
      privacy.register();
    }
    if (!requireLogin()) {
      return;
    }
    this.loadBill();
  },

  // loadBill 点击日期后才请求当天明细，按问答轮次展示。
  async loadBill() {
    this.setData({ loading: true, failed: false });
    try {
      const params = this.data.date ? { date: this.data.date } : {};
      const resp = await getUsageBill(params);
      const data = (resp && resp.data) || {};
      const rounds = Array.isArray(data.rounds) ? data.rounds : [];
      const rows = rounds.map((item, index) => ({
        key: `round-${index}`,
        time: item.time || "",
        tokensText: formatTokens(item.tokens)
      }));
      const other = Number(data.other_tokens) || 0;
      if (other > 0) {
        rows.push({
          key: "other",
          time: this.data.otherLabel,
          tokensText: formatTokens(other)
        });
      }
      this.setData({
        loading: false,
        empty: rows.length === 0,
        rows
      });
    } catch (error) {
      this.setData({ loading: false, failed: true, empty: false, rows: [] });
    }
  }
});
