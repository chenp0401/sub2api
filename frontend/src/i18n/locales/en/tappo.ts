// tappo: strings added by the fork, kept under the tappo namespace so upstream merges never collide.
export default {
  fiveHour: {
    label: '5-hour',
    short: '5h',
    limitLabel: '5-Hour Limit (USD)',
    limitHint:
      'Rolling window: starts with the first request after the previous window ends and resets 5 hours later. Leave empty for no limit.',
    planLimit: '5-Hour Limit',
    resetQuotaConfirm:
      "Reset the 5-hour, daily, weekly, and monthly usage quota for '{user}'? Usage will be zeroed; the 5-hour window restarts on the next request and the other windows restart from today."
  },
  fableQuota: {
    allModels: 'All models combined',
    fableSubset: 'Of which: Fable weekly cap',
    personalWeekly: 'Personal Fable weekly cap',
    usedOfLimit: 'Used this week / personal weekly cap (USD)',
    fable: 'Fable models',
    nonFable: 'Non-Fable models',
    weeklyBlocked: 'Weekly quota exhausted — 5h quota unavailable'
  },
  waffoPancake: {
    providerName: 'Waffo Pancake',
    merchantIdHint: 'Merchant ID from the Waffo Pancake dashboard, e.g. MER_xxx.',
    privateKeyHint:
      'RSA private key (PEM) downloaded when creating the API key in Waffo Pancake; it signs API requests. Register the matching public key in the Pancake dashboard.',
    storeIdHint: 'Store ID that receives payments, e.g. STO_xxx. Only webhooks from this store are processed.',
    productIdHint:
      'Published one-time product ID used for checkout, e.g. PROD_xxx. Each order overrides the product price with the order amount; balance top-ups and subscription plans share this product.',
    environmentHint:
      'prod is live; test uses test cards and never charges real money. Only webhook events from the selected environment are processed, verified with the Waffo public key of that environment.',
    webhookHint:
      'Add the following webhook URL to this store in the Waffo Pancake dashboard (for the environment selected above) and subscribe to at least order.completed.',
    guideSummary:
      'Waffo Pancake is a Merchant of Record hosted checkout: users pay on the Pancake page and Pancake calculates and remits taxes.',
    guideNote:
      'Create and publish a store and a one-time product in Pancake first, then fill in the fields above. Refunds cannot be issued from this system yet; refund in the Pancake dashboard and mark the order manually.'
  },
  creem: {
    providerName: 'Creem',
    apiKeyHint: 'API key from Developers → API Keys in the Creem dashboard. Test and live keys differ.',
    webhookSecretHint: 'Signing secret of the webhook under Developers → Webhooks in Creem, used to verify creem-signature.',
    productIdHint:
      'One-time product ID used for checkout, e.g. prod_xxx. Each order overrides the price with the order amount (custom_price); balance top-ups and subscription plans share this product.',
    currencyHint: 'Must match the currency of the Creem product. Creem charges at least 1.00 per order.',
    environmentHint:
      'prod calls api.creem.io; test calls test-api.creem.io (test cards, no real charges) and needs the test API key and webhook secret.',
    webhookHint:
      'Add the following URL under Developers → Webhooks in Creem, put the generated signing secret into Webhook Secret above, and subscribe to at least checkout.completed.',
    guideSummary:
      'Creem is a Merchant of Record hosted checkout: users pay on the Creem page and Creem calculates and remits taxes.',
    guideNote:
      'Create a one-time product in the Creem dashboard first, then fill in the fields above. Refunds cannot be issued from this system yet; refund in the Creem dashboard and mark the order manually.'
  },
  waffo: {
    providerName: 'Waffo',
    merchantIdHint: 'Merchant ID from the Waffo merchant dashboard.',
    apiKeyHint: 'API key from the Waffo merchant dashboard. Sandbox and production keys differ.',
    privateKeyHint:
      'Merchant RSA private key used to sign requests and webhook replies (PKCS#8 or PKCS#1, PEM or Base64). Upload the matching public key to the Waffo merchant dashboard.',
    publicKeyHint:
      'Waffo platform public key (from the Waffo merchant dashboard, PEM or Base64), used to verify Waffo responses and webhooks. Sandbox and production keys differ.',
    environmentHint: 'prod is live (api.waffo.com); test is the sandbox (api-sandbox.waffo.com) and needs the sandbox API key and public key.',
    payMethodTypeHint:
      'Optional. Restricts the checkout to specific methods, e.g. CREDITCARD,DEBITCARD or APPLEPAY. Leave empty to let the Waffo checkout show every available method.',
    guideSummary:
      'Waffo is an acquiring gateway: users pay on the Waffo checkout page. The notify URL is sent with every order, so nothing has to be configured in the Waffo dashboard.',
    guideNote:
      'Refunds can be issued from this system once refunds are allowed for the instance. The notify URL below must be a site address Waffo can reach.'
  }
}
