// 通用右箭头：CSS 绘制，由 flex 父容器垂直居中，避免文字字形上下偏移。
Component({
  properties: {
    // 箭头颜色
    color: {
      type: String,
      value: "#c9cfcd"
    },
    // 箭头边长（rpx）
    size: {
      type: Number,
      value: 14
    },
    // 线条粗细（rpx）
    stroke: {
      type: Number,
      value: 3
    }
  }
});
