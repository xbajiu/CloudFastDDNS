# SPDX-License-Identifier: Apache-2.0

include $(TOPDIR)/rules.mk
include $(INCLUDE_DIR)/version.mk

PKG_NAME:=luci-app-cloudfastddns
PKG_VERSION:=3.0.1
PKG_RELEASE:=1
CFD_ASSET_VERSION:=$(subst .,_,$(PKG_VERSION))-$(PKG_RELEASE)
CFD_VIEW_NAME:=config-$(CFD_ASSET_VERSION)

LUCI_TITLE:=LuCI support for CloudFastDDNS
LUCI_DESCRIPTION:=Manage the CloudFastDDNS service, speedtest tasks, IP lists, and Web console settings.
LUCI_DEPENDS:=+luci-base +cloudfastddns +rpcd-mod-file
LUCI_PKGARCH:=all

# Normalize Windows checkout file modes and cache-bust JS/CSS asset URLs.
define CloudFastPrepareFiles
	find $(PKG_BUILD_DIR)/root $(PKG_BUILD_DIR)/htdocs -type d -exec chmod 0755 {} +
	find $(PKG_BUILD_DIR)/root $(PKG_BUILD_DIR)/htdocs -type f -exec chmod 0644 {} +
	mv $(PKG_BUILD_DIR)/htdocs/luci-static/resources/view/cloudfastddns/config.js \
		$(PKG_BUILD_DIR)/htdocs/luci-static/resources/view/cloudfastddns/$(CFD_VIEW_NAME).js
	mv $(PKG_BUILD_DIR)/htdocs/luci-static/resources/view/cloudfastddns/config.css \
		$(PKG_BUILD_DIR)/htdocs/luci-static/resources/view/cloudfastddns/$(CFD_VIEW_NAME).css
	sed -i 's|"cloudfastddns/config"|"cloudfastddns/$(CFD_VIEW_NAME)"|g' \
		$(PKG_BUILD_DIR)/root/usr/share/luci/menu.d/luci-app-cloudfastddns.json
	sed -i 's|cloudfastddns/config.css|cloudfastddns/$(CFD_VIEW_NAME).css|g' \
		$(PKG_BUILD_DIR)/htdocs/luci-static/resources/view/cloudfastddns/$(CFD_VIEW_NAME).js
endef
Hooks/Prepare/Post += CloudFastPrepareFiles

define Package/luci-app-cloudfastddns/postinst
#!/bin/sh
if [ -z "$${IPKG_INSTROOT}" ]; then
	if [ -z "$$(uci -q get luci.languages.zh_cn)" ] && uci -q get luci.languages >/dev/null 2>&1; then
		uci set luci.languages.zh_cn='简体中文 (Simplified Chinese)'
		uci commit luci
	fi
	rm -f /tmp/luci-indexcache /tmp/luci-indexcache.*
	rm -rf /tmp/luci-modulecache/
	/etc/init.d/rpcd reload >/dev/null 2>&1 || true
fi
exit 0
endef

# Compile Simplified Chinese translations directly into luci-app-cloudfastddns
# so only a single .ipk / .apk package is required per format.
override LUCI_LANGUAGES:=

define CloudFastCompileI18n
	mkdir -p $(PKG_BUILD_DIR)/root$(LUCI_LIBRARYDIR)/i18n
	po2lmo $(CURDIR)/po/zh_Hans/cloudfastddns.po \
		$(PKG_BUILD_DIR)/root$(LUCI_LIBRARYDIR)/i18n/cloudfastddns.zh-cn.lmo
	chmod 0644 $(PKG_BUILD_DIR)/root$(LUCI_LIBRARYDIR)/i18n/cloudfastddns.zh-cn.lmo
endef
Hooks/Compile/Post += CloudFastCompileI18n

include $(TOPDIR)/feeds/luci/luci.mk

# call BuildPackage - OpenWrt buildroot signature
