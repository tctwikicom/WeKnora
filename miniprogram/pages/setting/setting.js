const { isLoggedIn, getAuth } = require("../../utils/config");
const { getLocale, getMessages, setLocale, t } = require("../../utils/i18n");
const {
  logout,
  fetchProfile,
  updateProfile,
  uploadAvatar,
  loadAvatarLocal
} = require("../../utils/request");

const LANGUAGE_VALUES = ["zh", "en"];

Page({
  data: {
    loggedIn: false,
    avatar: "",
    phone: "",
    nickname: "",
    languageLabels: ["中文", "English"],
    languageIndex: 0,
    settingLanguage: "",
    settingService: "",
    settingPrivacy: "",
    logoutText: "",
    profileNickname: "",
    phoneLabel: "",
    nicknameUnset: "",
    // 修改昵称弹框
    nicknameEditing: false,
    nicknameDraft: "",
    nicknameEditTitle: "",
    nicknamePlaceholder: "",
    cancelText: "",
    saveText: ""
  },

  onLoad() {
    this.refreshI18n();
    this.loadProfile();
  },

  onShow() {
    this.refreshI18n();
    this.loadProfile();
    this.bindPrivacyModal();
  },

  // 当前可见页注册隐私弹窗，避免弹窗挂到后台页面导致看不见。
  bindPrivacyModal() {
    const privacy = this.selectComponent("#privacyModal");
    if (privacy) {
      privacy.register();
    }
  },

  refreshI18n() {
    const locale = getLocale();
    let idx = LANGUAGE_VALUES.indexOf(locale);
    if (idx < 0) {
      idx = 0;
    }
    const m = getMessages(locale);
    const labels = [m.languageZh, m.languageEn];
    this.setData({
      loggedIn: isLoggedIn(),
      languageIndex: idx,
      languageLabels: labels,
      settingLanguage: m.settingLanguage,
      settingService: m.settingService,
      settingPrivacy: m.settingPrivacy,
      logoutText: m.logoutText,
      profileNickname: m.profileNickname,
      phoneLabel: m.phoneLabel,
      nicknameUnset: m.nicknameUnset,
      nicknameEditTitle: m.nicknameEditTitle,
      nicknamePlaceholder: m.nicknamePlaceholder,
      cancelText: m.batchCancel,
      saveText: m.saveProfile
    });
  },

  async loadProfile() {
    if (!isLoggedIn()) {
      this.setData({ loggedIn: false, avatar: "", phone: "", nickname: "" });
      return;
    }
    try {
      await fetchProfile();
    } catch (error) {
      // 拉取失败时回退本地已存资料，不阻断页面
    }
    if (!isLoggedIn()) {
      this.setData({ loggedIn: false, avatar: "", phone: "", nickname: "" });
      return;
    }
    const auth = getAuth();
    this.setData({
      loggedIn: true,
      phone: auth.maskedPhone,
      nickname: auth.nickname || ""
    });
    // 头像经本地文件渲染：真机 <image> 不支持加载 HTTP 图片。
    const avatar = await loadAvatarLocal(auth.avatar);
    if (isLoggedIn()) {
      this.setData({ avatar });
    }
  },

  async onChooseAvatar(event) {
    const temp = event.detail && event.detail.avatarUrl;
    if (!temp) {
      return;
    }
    this.setData({ avatar: temp });
    try {
      const profile = await uploadAvatar(temp);
      if (profile && profile.avatar) {
        const local = await loadAvatarLocal(profile.avatar);
        this.setData({ avatar: local || temp });
      }
    } catch (error) {
      wx.showToast({ title: t("avatarUploadFailed"), icon: "none" });
    }
  },

  // 昵称旁的编辑按钮：打开修改弹框并回填当前昵称
  openNicknameEdit() {
    this.setData({ nicknameEditing: true, nicknameDraft: this.data.nickname || "" });
  },

  closeNicknameEdit() {
    this.setData({ nicknameEditing: false });
  },

  noop() {},

  onNicknameDraftInput(event) {
    this.setData({ nicknameDraft: (event.detail.value || "").slice(0, 20) });
  },

  // type=nickname 审核结果；timeout 不拦，pass=false 清空并提示
  onNicknameDraftReview(event) {
    const detail = event.detail || {};
    if (detail.timeout) {
      return;
    }
    if (!detail.pass) {
      this.setData({ nicknameDraft: "" });
      wx.showToast({ title: t("nicknameReviewFail"), icon: "none" });
    }
  },

  async saveNickname() {
    const value = (this.data.nicknameDraft || "").trim();
    if (!value) {
      wx.showToast({ title: t("nicknameEmpty"), icon: "none" });
      return;
    }
    try {
      await updateProfile({ nickname: value });
      await fetchProfile();
    } catch (error) {
      wx.showToast({ title: t("nicknameSaveFail"), icon: "none" });
      return;
    }
    const auth = getAuth();
    this.setData({
      nickname: auth.nickname || value,
      nicknameEditing: false
    });
    wx.showToast({ title: t("profileSaved"), icon: "success" });
  },

  onLanguageChange(event) {
    const idx = Number(event.detail.value);
    if (idx === this.data.languageIndex) {
      return;
    }
    wx.showModal({
      title: t("languageConfirmTitle"),
      content: t("languageConfirm"),
      success: (res) => {
        if (res.confirm) {
          setLocale(LANGUAGE_VALUES[idx] || "zh");
        }
        this.refreshI18n();
      }
    });
  },

  openService() {
    wx.navigateTo({ url: "/pages/agreement/agreement?type=service" });
  },

  openPrivacy() {
    wx.navigateTo({ url: "/pages/agreement/agreement?type=privacy" });
  },

  onLogout() {
    wx.showModal({
      title: t("logoutText"),
      content: t("logoutConfirm"),
      success: (res) => {
        if (res.confirm) {
          logout();
          wx.showToast({ title: t("logoutSuccess"), icon: "success" });
          setTimeout(() => {
            wx.switchTab({ url: "/pages/settings/settings" });
          }, 600);
        }
      }
    });
  }
});
