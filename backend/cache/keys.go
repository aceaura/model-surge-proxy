package cache

const keyPrefix = "msp:"

func SubscriptionKey(id string) string { return keyPrefix + "subscription:" + id }

func EgressKey(id string) string { return keyPrefix + "egress:" + id }

func SettingsKey() string { return keyPrefix + "settings:service" }
