// tappo: 二开新增文案，集中在 tappo 命名空间，避免与上游 key 冲突、方便合并上游。
export default {
  fiveHour: {
    label: '5 小时',
    short: '5h',
    limitLabel: '5 小时限额（USD）',
    limitHint: '滚动窗口：上一个窗口结束后的首次请求开始计时，5 小时后重置。留空表示不限制。',
    planLimit: '5 小时限额',
    resetQuotaConfirm:
      "确定要重置 '{user}' 的 5 小时、每日、每周和每月用量配额吗？用量将归零，5 小时窗口在下次请求时重新开始，其余窗口从今天开始重新计算。"
  },
  fableQuota: {
    allModels: '所有模型合计',
    fableSubset: '其中：Fable 周上限',
    personalWeekly: '个人 Fable 周上限',
    usedOfLimit: '本周已用 / 个人周上限（美元）',
    fable: 'Fable 系列',
    nonFable: '非 Fable 系列',
    weeklyBlocked: '周限已满，5h 额度暂不可用'
  },
  waffoPancake: {
    providerName: 'Waffo Pancake',
    merchantIdHint: 'Waffo Pancake 后台的商户 ID，形如 MER_xxx。',
    privateKeyHint: '在 Waffo Pancake 后台生成 API 密钥时下载的 RSA 私钥（PEM），用于签名 API 请求；对应的公钥需登记在 Pancake 后台。',
    storeIdHint: '收款店铺 ID，形如 STO_xxx。只处理该店铺的 webhook。',
    productIdHint: '用于收款的一次性商品 ID，形如 PROD_xxx（需已发布）。每笔订单按实际金额覆盖商品价格，余额充值与订阅套餐共用这一个商品。',
    environmentHint: 'prod 为正式环境；test 为测试环境（测试卡付款，不产生真实扣款）。只处理与此一致的 webhook 事件，并使用对应环境的 Waffo 公钥验签。',
    webhookHint: '请在 Waffo Pancake 后台为该店铺添加以下 Webhook 地址（与上面选择的环境对应），事件至少包含 order.completed。',
    guideSummary: 'Waffo Pancake 是 Merchant of Record 托管收银台：用户跳转到 Pancake 页面付款，税费由 Pancake 计算和代缴。',
    guideNote: '先在 Pancake 后台创建店铺与一次性商品并发布，再填写上方各项。暂不支持在本系统发起退款，如需退款请在 Pancake 后台处理后在订单中手动标记。'
  },
  creem: {
    providerName: 'Creem',
    apiKeyHint: 'Creem 后台 Developers → API Keys 中的密钥。测试环境与正式环境的密钥不同。',
    webhookSecretHint: 'Creem 后台 Developers → Webhooks 中该 Webhook 的签名密钥，用于校验 creem-signature。',
    productIdHint:
      '用于收款的一次性商品 ID，形如 prod_xxx。每笔订单按实际金额（custom_price）覆盖商品价格，余额充值与订阅套餐共用这一个商品。',
    currencyHint: '必须与 Creem 商品的币种一致。Creem 单笔金额最低 1.00。',
    environmentHint:
      'prod 调用 api.creem.io；test 调用 test-api.creem.io（测试卡付款，不产生真实扣款），需配合测试环境的 API Key 与 Webhook 密钥。',
    webhookHint:
      '请在 Creem 后台 Developers → Webhooks 添加以下地址，并把生成的签名密钥填到上方 Webhook Secret；事件至少包含 checkout.completed。',
    guideSummary: 'Creem 是 Merchant of Record 托管收银台：用户跳转到 Creem 页面付款，税费由 Creem 计算和代缴。',
    guideNote:
      '先在 Creem 后台创建一个一次性付款（one-time）商品，再填写上方各项。暂不支持在本系统发起退款，如需退款请在 Creem 后台处理后在订单中手动标记。'
  },
  waffo: {
    providerName: 'Waffo',
    merchantIdHint: 'Waffo 商户后台的商户号（Merchant ID）。',
    apiKeyHint: 'Waffo 商户后台的 API Key。沙箱与正式环境的 Key 不同。',
    privateKeyHint: '商户 RSA 私钥，用于签名请求与回调应答（PKCS#8 或 PKCS#1，PEM 或 Base64 均可）；对应公钥需上传到 Waffo 商户后台。',
    publicKeyHint: 'Waffo 平台公钥（在 Waffo 商户后台获取，PEM 或 Base64），用于验证 Waffo 的应答与回调签名。沙箱与正式环境的公钥不同。',
    environmentHint: 'prod 为正式环境（api.waffo.com）；test 为沙箱环境（api-sandbox.waffo.com），需配合沙箱的 API Key 与公钥。',
    payMethodTypeHint: '可选，限定收银台的支付方式，例如 CREDITCARD,DEBITCARD 或 APPLEPAY；留空由 Waffo 收银台展示全部可用方式。',
    guideSummary: 'Waffo 是收单网关：用户跳转到 Waffo 收银台付款，回调地址随每笔订单发送，无需在 Waffo 后台单独配置。',
    guideNote: '支持在本系统发起退款（开启「允许退款」后可用）。下方回调地址需填写 Waffo 能访问到的站点地址。'
  }
}
