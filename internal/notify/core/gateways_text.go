package core

// gatewayDownText is the text of a farm incident: %s is the gateway alias, then the farm name.
const gatewayDownText = "optdesk: 网关 %s 的数据服务器 %s 已断开,请到该网关重新登录。"

// gatewayUpText is the text of a recovery: %s is the gateway alias.
const gatewayUpText = "optdesk: 网关 %s 已恢复。"

// historyFarmName is the farm the history probe of pyside names; its break means history requests hang.
const historyFarmName = "ushmds"

// gatewayHistoryText is the text of a broken history farm: %s is the gateway alias. A new client id was tried.
const gatewayHistoryText = "optdesk: 网关 %s 的历史数据不可用,换 clientId 重连也没有恢复,请重启 IB Gateway。"
