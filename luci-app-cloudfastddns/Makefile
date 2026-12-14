# SPDX-License-Identifier: Apache-2.0

include $(TOPDIR)/rules.mk
include $(INCLUDE_DIR)/version.mk

PKG_NAME:=luci-app-cloudfastddns
PKG_VERSION:=3.0.0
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
	rm -f /tmp/luci-indexcache /tmp/luci-indexcache.*
	rm -rf /tmp/luci-modulecache/
	/etc/init.d/rpcd reload >/dev/null 2>&1 || true
fi
exit 0
endef

# Keep the canonical catalog in po/zh_Hans while preserving compatibility
# across both OpenWrt 24.10/25.12 luci.mk and older Lean/LEDE SDKs.
override LUCI_LANGUAGES = $(if $(LUCI_LC_ALIAS.zh_Hans),zh_Hans)

override define Package/luci-i18n-cloudfastddns-zh-cn/postinst
#!/bin/sh
[ -n "$${IPKG_INSTROOT}" ] && exit 0
defaults=/etc/uci-defaults/luci-i18n-cloudfastddns-zh-cn
[ -f "$$defaults" ] || exit 0
(. "$$defaults") && rm -f "$$defaults"
endef

include $(TOPDIR)/feeds/luci/luci.mk

ifeq ($(LUCI_LC_ALIAS.zh_Hans),)
  $(eval $(call LuciTranslation,zh-cn))

  define Package/luci-i18n-cloudfastddns-zh-cn/install
	$(INSTALL_DIR) $(1)/etc/uci-defaults $(1)$(LUCI_LIBRARYDIR)/i18n
	echo "uci set luci.languages.zh_cn='$(LUCI_LANG.zh-cn)'; uci commit luci" \
		> $(1)/etc/uci-defaults/luci-i18n-cloudfastddns-zh-cn
	po2lmo $(CURDIR)/po/zh_Hans/cloudfastddns.po $(1)$(LUCI_LIBRARYDIR)/i18n/cloudfastddns.zh-cn.lmo
  endef

  $(eval $(call BuildPackage,luci-i18n-cloudfastddns-zh-cn))
endif

# call BuildPackage - OpenWrt buildroot signature
