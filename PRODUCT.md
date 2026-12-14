# PRODUCT

**CENG Vitrin / CENG Showcase** is an unofficial student demo site for the Okan University
Computer Engineering Department (Okan Üniversitesi Bilgisayar Mühendisliği).
Footer on every page: "Unofficial student demo. Not affiliated with Okan University."

## Who it is for
Students and visitors who want a quick look at department themes and student projects,
plus a course demo of deploying a stateless Go service on VibeHub.

## What it does
- Landing page: navy header with an original seal, black faculty strip, PCB-style hero,
  fake live console, short department intro.
- AI chat (`/chat`) through the VibeHub AI gateway; shows "AI not configured" without it.
- Contact form (`/mail`) through the VibeHub mail gateway; shown disabled without it.
- Chat and the contact form also need SSO: with the gateway linked but SSO off they stay off.
- Control panel (`/app`) listing linked components by env var presence, never values.
- Optional SSO (`/login`, `/logout`) only when the platform injects `VK_AUTH_*`.
- Turkish by default, English via `?lang=en` (remembered in a cookie).

## Look and feel
"Faculty PCB showcase": navy and crimson, Red Hat Display / Red Hat Text (self-hosted).

## Out of scope
Official university content, real student data, user accounts beyond SSO sessions.
