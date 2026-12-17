// 小程序入口配置：4 Tab（发现/猫立方/消息/我的，均为主包壳页）；
// 发现 = 广场 + 圈子双频道；重功能（详情/开通/搜索）放分包按需加载。
export default defineAppConfig({
  // 语音输入（p9-voice-feedback）：先在微信后台「设置 → 第三方设置 → 插件管理」添加
  // 「微信同声传译」（provider: wx069ba97219f66d99），再取消下面注释，并把 version
  // 改成插件页显示的版本。未添加插件就声明会导致开发者工具/上传报「插件未找到」，故默认关闭。
  // plugins: {
  //   WechatSI: { version: '0.3.5', provider: 'wx069ba97219f66d99' },
  // },
  pages: [
    'pages/discover/index',
    'pages/home-circle/index',
    'pages/home-cube/index',
    'pages/messages/index',
    'pages/feedback/index',
    'pages/mine/index',
    'pages/mine/activities',
    'pages/about/index',
    'pages/settings/index',
    'pages/settings/agreement',
    'pages/settings/font',
    'pages/subaccounts/index',
  ],
  subPackages: [
    { root: 'pages/content', pages: ['detail', 'publish', 'mine', 'signups'] },
    { root: 'pages/member', pages: ['open'] },
    { root: 'pages/search', pages: ['index'] },
    { root: 'pages/card', pages: ['index', 'edit', 'mine', 'org', 'preview'] },
    { root: 'pages/msg', pages: ['chat', 'notices'] },
    { root: 'pages/social', pages: ['favorites', 'follows'] },
    { root: 'pages/auth', pages: ['enter', 'phone', 'identity'] },
  { root: 'pages/join', pages: ['person', 'org'] },
    { root: 'pages/verify', pages: ['index', 'person', 'qualification', 'person-enterprise', 'org-relation', 'enterprise', 'institution', 'progress'] },
    // 入驻审核（个人/组织的身份真实性核验）
    { root: 'pages/onboarding', pages: ['index'] },
    { root: 'pages/cube', pages: ['create', 'detail', 'edit', 'project', 'project-detail', 'task', 'report'] },
    { root: 'pages/circle', pages: ['index', 'create', 'detail', 'applications', 'publish', 'settings', 'mounts'] },
    { root: 'pages/support', pages: ['index'] },
    { root: 'pages/channel', pages: ['index', 'join'] },
  ],
  preloadRule: {
    'pages/discover/index': { network: 'all', packages: ['pages/circle'] },
    'pages/home-circle/index': { network: 'all', packages: ['pages/circle'] },
    'pages/messages/index': { network: 'all', packages: ['pages/circle'] },
  },
  window: {
    backgroundTextStyle: 'light',
    navigationBarBackgroundColor: '#F8F7F4',
    navigationBarTitleText: '猫平方',
    navigationBarTextStyle: 'black',
  },
  tabBar: {
    color: '#8A857C',
    selectedColor: '#2563EB',
    backgroundColor: '#ffffff',
    borderStyle: 'white',
    list: [
      {
        pagePath: 'pages/discover/index',
        text: '广场',
        iconPath: 'assets/tabbar/square.png',
        selectedIconPath: 'assets/tabbar/square-active.png',
      },
      {
        pagePath: 'pages/home-circle/index',
        text: '圈子',
        iconPath: 'assets/tabbar/circle.png',
        selectedIconPath: 'assets/tabbar/circle-active.png',
      },
      {
        pagePath: 'pages/home-cube/index',
        text: '猫立方',
        iconPath: 'assets/tabbar/cube.png',
        selectedIconPath: 'assets/tabbar/cube-active.png',
      },
      {
        pagePath: 'pages/messages/index',
        text: '消息',
        iconPath: 'assets/tabbar/message.png',
        selectedIconPath: 'assets/tabbar/message-active.png',
      },
      {
        pagePath: 'pages/mine/index',
        text: '我的',
        iconPath: 'assets/tabbar/mine.png',
        selectedIconPath: 'assets/tabbar/mine-active.png',
      },
    ],
  },
})
