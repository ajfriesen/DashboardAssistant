---
title: Sponsor Dashboard Assistant
sidebar:
  hide: true
---

Dashboard Assistant is built and maintained by one person, in the open. Everything
it does today, from flashing to the dashboard on your wall, is free for personal use
and stays free.

A few features take a lot of work to build and keep running, and those need a
**license**. Buying one is how you sponsor the project: it pays for the work, and it
unlocks those features on your devices.

[Get a license&nbsp;→](#pricing)
[What it unlocks](#what-a-license-unlocks)
{.da-buttons}

## What a license unlocks

- {{< icon "microphone" >}} **The voice assistant on the device.** A wake word on the
  device itself, your Home Assistant voice pipeline, and an avatar on screen while
  it listens and answers.
- {{< icon "sparkles" >}} **Every licensed feature that comes later.** A license covers
  future licensed features too, at no extra cost.

Without a license, everything else works as it does today: the dashboard, flashing,
updates, Home Assistant pairing, screen and brightness control.

## Pricing

<div class="da-pricing">
<div class="da-price">

### Yearly

<p class="da-price__amount">{{< license "yearly" >}}<span> / year</span></p>

- All licensed features, including future ones
- Up to {{< license "devices" >}} devices in one household
- Renews every year, cancel any time

[Buy yearly&nbsp;→]({{< license "checkoutYearly" >}})
{.da-buttons}

</div>
<div class="da-price">

### Lifetime

<p class="da-price__amount">{{< license "lifetime" >}}<span> once</span></p>

- All licensed features, including future ones
- Up to {{< license "devices" >}} devices in one household
- Pay once, never expires

[Buy lifetime&nbsp;→]({{< license "checkoutLifetime" >}})
{.da-buttons}

</div>
</div>

Prices include VAT. Payment is handled by [Creem](https://www.creem.io/), which
sells the license as reseller and sends your invoice. You can pay by card, Apple Pay
or Google Pay, without an account. The [terms](legal/terms.md) apply.

## How it works

1. **Buy a license.** Your license key arrives by email a moment later.
2. **Enter the key** in the Dashboard Assistant integration in Home Assistant.
3. **That's it.** The device checks the key with the license server once a day. If
   it can't reach the server, it keeps working for 30 days.

The check sends the key and an anonymous code for the device, nothing else. See the
[privacy policy](legal/datenschutz.md#license-check-en).

## Managing your license

- **Cancel a yearly license** in Creem's [customer portal]({{< license "portal" >}}),
  with the email address you bought it with. It stays active until the end of the
  year you paid for.
- **New device?** A license covers {{< license "devices" >}} devices at a time. To
  move it to another one, email me and I'll free up a slot.
- **Questions, a refund, or a lost key:** email
  [{{< license "support" >}}](mailto:{{< license "support" >}}). I answer within
  three working days.

## Not in a position to buy a license?

That's completely fine. These help just as much:

- {{< icon "star" >}} **Star the [repo](https://github.com/ajfriesen/DashboardAssistant)**: it's
  the cheapest, most effective boost.
- {{< icon "speakerphone" >}} **Tell people.** Post your setup, share a screenshot, mention it in your
  Home Assistant community.
- {{< icon "chat-alt-2" >}} **Report bugs.** Bug reports, docs fixes or just a thank-you on
  [GitHub discussions](https://github.com/ajfriesen/DashboardAssistant/discussions).

## Where the money goes

- **Test hardware.** Panels, mini-PCs and single-board computers to develop and
  verify against.
- **Hosting & CI.** Image storage, the build pipeline that ships every release, and
  the license server.
- **Time.** The hours to fix bugs, maintain and update, write docs and ship the next
  feature instead of the next side project.

Thank you for keeping the project alive.
