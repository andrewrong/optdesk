package core

// gatewayDownText is the text of a farm incident: %s is the gateway alias, then the farm name.
const gatewayDownText = "optdesk: 网关 %s 的数据服务器 %s 已断开,请到该网关重新登录。"

// gatewayUpText is the text of a recovery: %s is the gateway alias.
const gatewayUpText = "optdesk: 网关 %s 已恢复。"

// historyFarmName is the farm the history probe of pyside names; its break means history requests hang.
const historyFarmName = "ushmds"

// gatewayHistoryText is the text of a broken history farm: %s is the gateway alias. Quotes are not affected; the gateway
// UI looks normal and needs a restart.
const gatewayHistoryText = "optdesk: 网关 %s 的历史数据服务断开了，报价不受影响。网关界面看起来正常，需要重启 IB Gateway；恢复后会自动补数据。"

// gatewayConnText is the text of a lost connection (notify.ConnGrace or longer): %s is the gateway alias.
const gatewayConnText = "optdesk: 网关 %s 与 IBKR 的连接已断开超过 10 分钟，报价和历史数据都取不到。请看一下网关窗口；网络恢复后它通常会自己重连。"
