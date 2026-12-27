const { getAuth, isLoggedOut } = require("../../utils/config");
const { t, getMessages, getLocale } = require("../../utils/i18n");
const { ensureLogin, fetchProfile, updateProfile, loginByWechatPhone, loginWithPhoneMock } = require("../../utils/request");

const PHONE_RE = /^1[3-9]\d{9}$/;
const COUNTDOWN_SECONDS = 60;

Component({
  options: {
    multipleSlots: false
  },

  data: {
    visible: false,
    entered: false,
    mode: "quick",
    phone: "",
    code: "",
    agreed: false,
    countdown: 0,
    maskedPhone: "",
    appName: "",
    loginWelcome: "",
    applyPhoneTitle: "",
    applyPhoneDesc: "",
    bindPhoneLabel: "",
    denyBtn: "",
    otherPhone: "",
    backOther: "",
    quickLogin: "",
    smsSwitch: "",
    phonePlaceholder: "",
    codePlaceholder: "",
    getCode: "",
    smsLoginBtn: "",
    agreePrefix: "",
    serviceAgreement: "",
    privacyPolicy: "",
    agreeSuffix: "",
    // 首次登录补昵称步骤
    askNickname: false,
    nickname: "",
    // "" 未选方式 / "wechat" 用微信昵称 / "manual" 自己输入
    nicknameMode: "",
    nicknameFocus: false,
    nicknameTitle: "",
    nicknameDesc: "",
    nicknameUseWechat: "",
    nicknameUseManual: "",
    nicknameConfirm: "",
    nicknameSkip: "",
    nicknamePlaceholder: ""
  },

  attached() {
    const app = getApp();
    this._open = () => this.open();
    app.showLoginSheet = this._open;
    this.refreshI18n();
  },

  detached() {
    const app = getApp();
    if (app && app.showLoginSheet === this._open) {
      app.showLoginSheet = null;
    }
    if (this.timer) {
      clearInterval(this.timer);
      this.timer = null;
    }
  },

  methods: {
    open() {
      this.refreshI18n();
      const auth = getAuth();
      this.setData({ maskedPhone: auth.maskedPhone, visible: true, askNickname: false, nickname: "", nicknameMode: "", nicknameFocus: false, mode: "quick" });
      // 下一帧再加进入态，触发遮罩淡入 + 卡片上滑。
      setTimeout(() => this.setData({ entered: true }), 30);
      // 拉取后端已有资料：登录过的用户回显缓存脱敏号；首次无资料则保持空，按钮回退通用文案。
      // 主动退出后不再自动拉资料，避免静默恢复登录态。
      if (!isLoggedOut()) {
        this.loadExistingProfile();
      }
    },

    // loadExistingProfile 向后端拉取当前用户资料，回填本地脱敏手机号。
    async loadExistingProfile() {
      try {
        await fetchProfile();
        const auth = getAuth();
        this.setData({ maskedPhone: auth.maskedPhone || "" });
      } catch (error) {
        // 未取得资料不阻断弹层展示。
      }
    },

    close() {
      this.setData({ entered: false });
      setTimeout(() => this.setData({ visible: false }), 280);
    },

    refreshI18n() {
      const m = getMessages(getLocale());
      this.setData({
        appName: m.appName,
        loginWelcome: m.loginWelcome,
        applyPhoneTitle: m.applyPhoneTitle,
        applyPhoneDesc: m.applyPhoneDesc,
        bindPhoneLabel: m.bindPhoneLabel,
        denyBtn: m.denyBtn,
        otherPhone: m.otherPhone,
        backOther: m.backOther,
        quickLogin: m.quickLogin,
        smsSwitch: m.smsSwitch,
        phonePlaceholder: m.phonePlaceholder,
        codePlaceholder: m.codePlaceholder,
        getCode: m.getCode,
        smsLoginBtn: m.smsLoginBtn,
        agreePrefix: m.agreePrefix,
        serviceAgreement: m.serviceAgreement,
        privacyPolicy: m.privacyPolicy,
        agreeSuffix: m.agreeSuffix,
        nicknameTitle: m.nicknameTitle,
        nicknameDesc: m.nicknameDesc,
        nicknameConfirm: m.nicknameConfirm,
        nicknameSkip: m.nicknameSkip,
        nicknamePlaceholder: m.nicknamePlaceholder,
        nicknameUseWechat: m.nicknameUseWechat,
        nicknameUseManual: m.nicknameUseManual
      });
    },

    stopPropagation() {},

    onDeny() {
      this.close();
    },

    onSwitchSms() {
      this.setData({ mode: "sms" });
    },

    onSwitchQuick() {
      this.setData({ mode: "quick" });
    },

    onPhoneInput(event) {
      this.setData({ phone: (event.detail.value || "").replace(/\D/g, "") });
    },

    onCodeInput(event) {
      this.setData({ code: (event.detail.value || "").replace(/\D/g, "") });
    },

    onToggleAgree() {
      this.setData({ agreed: !this.data.agreed });
    },

    onGetCode() {
      if (this.data.countdown > 0) {
        return;
      }
      // 短信通道尚未接入，此处仅做倒计时占位，不真正下发验证码。
      this.setData({ countdown: COUNTDOWN_SECONDS });
      this.timer = setInterval(() => {
        const next = this.data.countdown - 1;
        this.setData({ countdown: next });
        if (next <= 0 && this.timer) {
          clearInterval(this.timer);
          this.timer = null;
        }
      }, 1000);
    },

    openService() {
      wx.navigateTo({ url: "/pages/agreement/agreement?type=service" });
    },

    openPrivacy() {
      wx.navigateTo({ url: "/pages/agreement/agreement?type=privacy" });
    },

    // 登录后展示昵称步骤：已有昵称回填，用户可改可跳过；没有昵称则留空待选。
    async goNicknameStep() {
      let nickname = "";
      try {
        const resp = await fetchProfile();
        nickname = (((resp && resp.data) || {}).nickname || "").trim();
      } catch (error) {
        // 拉不到资料按无昵称处理，不阻断登录
      }
      // 已有昵称直接进输入态并回填，让用户看到并可改；没有才先选方式。
      this.setData({
        askNickname: true,
        nickname,
        nicknameMode: nickname ? "manual" : "",
        nicknameFocus: false
      });
    },

    // 选「使用微信昵称」：聚焦 input[type=nickname]，键盘上方会出现「微信昵称」候选，点一下填入。
    onUseWechatNickname() {
      this.setData({ nicknameMode: "wechat", nicknameFocus: true });
    },

    // 选「自己输入」：切普通文本输入，用户手动打字。
    onManualNickname() {
      this.setData({ nicknameMode: "manual", nicknameFocus: true });
    },

    onNicknameInput(event) {
      this.setData({ nickname: (event.detail.value || "").slice(0, 20) });
    },

    // type=nickname 的安全审核结果；timeout 表示未返回结论，放行由用户继续操作。
    onNicknameReview(event) {
      const detail = event.detail || {};
      if (detail.timeout) {
        return;
      }
      if (!detail.pass) {
        this.setData({ nickname: "" });
        wx.showToast({ title: t("nicknameReviewFail"), icon: "none" });
      }
    },

    async onNicknameConfirm() {
      const value = (this.data.nickname || "").trim();
      if (value) {
        wx.showLoading({ title: t("logging") });
        try {
          await updateProfile({ nickname: value });
          await fetchProfile();
        } catch (error) {
          wx.hideLoading();
          wx.showToast({ title: t("nicknameSaveFail"), icon: "none" });
          return;
        }
        wx.hideLoading();
      }
      this.finishNickname();
    },

    onNicknameSkip() {
      this.finishNickname();
    },

    finishNickname() {
      this.setData({ askNickname: false, nickname: "", nicknameMode: "", nicknameFocus: false });
      this.afterLogin();
    },

    afterLogin() {
      this.triggerEvent("success");
      this.close();
      wx.showToast({ title: t("loginSuccess"), icon: "success" });
    },

    async onQuickLogin(event) {
      if (!this.data.agreed) {
        wx.showToast({ title: t("agreeRequired"), icon: "none" });
        return;
      }
      const detail = event.detail || {};
      const code = detail.code;
      console.warn("[login-sheet] getPhoneNumber:", JSON.stringify({
        errMsg: detail.errMsg || "",
        hasCode: !!code,
        hasEncrypted: !!detail.encryptedData,
        hasCloudID: !!detail.cloudID
      }));
      if (!code) {
        wx.showToast({ title: t("phoneDenied"), icon: "none" });
        return;
      }
      wx.showLoading({ title: t("logging") });
      try {
        await loginByWechatPhone(code);
        wx.hideLoading();
        this.goNicknameStep();
      } catch (error) {
        wx.hideLoading();
        wx.showToast({ title: t("phoneBindFailed"), icon: "none" });
      }
    },

    onSmsLogin() {
      if (!this.data.agreed) {
        wx.showToast({ title: t("agreeRequired"), icon: "none" });
        return;
      }
      if (!PHONE_RE.test(this.data.phone)) {
        wx.showToast({ title: t("phoneInvalid"), icon: "none" });
        return;
      }
      if (!this.data.code) {
        wx.showToast({ title: t("codeRequired"), icon: "none" });
        return;
      }
      // TODO: 短信验证码通道就绪后，改为后端校验手机号 + 验证码并换取正式票据。
      loginWithPhoneMock(this.data.phone);
      this.goNicknameStep();
    },
  }
});
