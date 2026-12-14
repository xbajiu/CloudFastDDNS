# SPDX-License-Identifier: MIT

include $(TOPDIR)/rules.mk

PKG_NAME:=cloudfastddns
PKG_VERSION:=3.0.0
PKG_RELEASE:=1

PKG_LICENSE:=MIT
PKG_MAINTAINER:=xbajiu <https://github.com/xbajiu/CloudFastDDNS>

CFD_ARCH:=
CFD_PKG_TAR:=

ifeq ($(ARCH),x86_64)
  CFD_ARCH:=amd64
  CFD_PKG_TAR:=cloudfastddns_linux_amd64.tar.gz
endif
ifeq ($(ARCH),aarch64)
  CFD_ARCH:=arm64
  CFD_PKG_TAR:=cloudfastddns_linux_arm64.tar.gz
endif
ifeq ($(ARCH),arm)
  CFD_ARCH:=armv7
  CFD_PKG_TAR:=cloudfastddns_linux_armv7.tar.gz
endif
ifeq ($(ARCH),mipsel)
  CFD_ARCH:=mipsle
  CFD_PKG_TAR:=cloudfastddns_openwrt_mipsle.tar.gz
endif

PREBUILT_BIN:=$(CURDIR)/prebuilt/cloudfastddns_$(CFD_ARCH)

ifeq ($(wildcard $(PREBUILT_BIN)),)
  ifneq ($(CFD_PKG_TAR),)
    PKG_SOURCE:=$(CFD_PKG_TAR)
    PKG_SOURCE_URL:=https://github.com/xbajiu/CloudFastDDNS/releases/download/v$(PKG_VERSION)
    PKG_HASH:=skip
  endif
endif

PKG_BUILD_DIR:=$(BUILD_DIR)/$(PKG_NAME)-$(PKG_VERSION)

include $(INCLUDE_DIR)/package.mk

# Disable OpenWrt's binary strip since the Go binary is already stripped with -s -w.
RSTRIP:=:

define Package/cloudfastddns
  SECTION:=net
  CATEGORY:=Network
  TITLE:=CloudFastDDNS - Cloudflare SpeedTest DDNS
  DEPENDS:=@(x86_64||aarch64||arm||mipsel) +ca-bundle
  URL:=https://github.com/xbajiu/CloudFastDDNS
endef

define Package/cloudfastddns/description
  Pure Go Cloudflare SpeedTest automatic DDNS utility with an embedded Web UI (port 9909),
  built-in cron scheduler, /etc/hosts sync, and multi-channel notifications.
  Downloads cfst independently on first run according to router architecture.
endef

define Package/cloudfastddns/conffiles
/etc/config/cloudfastddns
endef

define Build/Prepare
	mkdir -p $(PKG_BUILD_DIR)
ifneq ($(wildcard $(PREBUILT_BIN)),)
	$(CP) $(PREBUILT_BIN) $(PKG_BUILD_DIR)/cloudfastddns
else
	gzip -dc $(DL_DIR)/$(PKG_SOURCE) | $(HOST_TAR) -C $(PKG_BUILD_DIR) -xf -
endif
	$(Build/Patch)
endef

define Build/Compile
endef

define Package/cloudfastddns/install
	$(INSTALL_DIR) $(1)/usr/bin
	$(INSTALL_BIN) $(PKG_BUILD_DIR)/cloudfastddns $(1)/usr/bin/cloudfastddns
	$(INSTALL_DIR) $(1)/usr/libexec
	$(INSTALL_BIN) ./files/cloudfastddns-call $(1)/usr/libexec/cloudfastddns-call
	$(INSTALL_DIR) $(1)/usr/share/cloudfastddns
	echo '$(if $(ARCH_PACKAGES),$(ARCH_PACKAGES),$(CFD_ARCH))' > $(1)/usr/share/cloudfastddns/arch
	echo 'v$(PKG_VERSION)' > $(1)/usr/share/cloudfastddns/version
	date -u '+%Y-%m-%d' > $(1)/usr/share/cloudfastddns/build-date
	$(INSTALL_DIR) $(1)/etc/init.d
	$(INSTALL_BIN) ./files/cloudfastddns.init $(1)/etc/init.d/cloudfastddns
	$(INSTALL_DIR) $(1)/etc/config
	$(INSTALL_CONF) ./files/cloudfastddns.uci $(1)/etc/config/cloudfastddns
endef

define Package/cloudfastddns/prerm
#!/bin/sh
if [ -z "$${IPKG_INSTROOT}" ] && [ "$${PKG_UPGRADE}" != 1 ]; then
	/etc/init.d/cloudfastddns stop >/dev/null 2>&1 || true
fi
exit 0
endef

$(eval $(call BuildPackage,cloudfastddns))
