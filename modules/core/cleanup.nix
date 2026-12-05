# Image slimming for the appliance: strip things a headless single-app kiosk
# never uses. Keeps the image smaller and the build faster.
{ lib, pkgs, ... }:
{
  # Docs we never read on an appliance (man/info/nixos manual/HTML docs).
  documentation = {
    enable = false;
    nixos.enable = false;
    man.enable = false;
    info.enable = false;
    doc.enable = false;
  };

  # Speech synthesis. Something in the graphical stack pulls speech-dispatcher
  # into the system path, which drags in espeak-ng + flite + freepats and the
  # ~645 MiB mbrola-voices set — roughly 800 MiB total. The kiosk (Chromium on
  # HA) does no client-side Web Speech synthesis, so cut the whole chain.
  services.speechd.enable = lib.mkForce false;

  # Fonts: a dashboard shows Home Assistant in whatever language it is set to,
  # so every script HA ships a language in needs a font (the
  # language-scripts-have-fonts check holds this). noto-fonts covers the
  # non-CJK scripts and noto-fonts-cjk-sans Chinese, Japanese and Korean.
  # The default set would also pull in CJK serif (~55 MiB more), which a
  # dashboard doesn't need, so pick the packages by hand.
  fonts.enableDefaultPackages = false;
  fonts.packages = with pkgs; [
    dejavu_fonts
    liberation_ttf
    noto-fonts
    noto-fonts-cjk-sans
    noto-fonts-color-emoji
  ];

  # No cellular modem on this hardware — stop NetworkManager from launching
  # ModemManager. (Runtime only; NetworkManager still references the package.)
  systemd.services.ModemManager.enable = false;
}
