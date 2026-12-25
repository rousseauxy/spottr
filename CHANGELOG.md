# Changelog

What each release delivered. Releases before 0.7.5 are described in the message of their tag.

## 0.8.0 - 2026-12-25

- Added: Spottr can be installed as an app, with its own home-screen icon and window.

## 0.7.5 - 2026-12-25

- Fixed: an NZB split over several Usenet articles is now downloaded whole. Only its first article was fetched, so the
  download and send-to-SABnzbd answered 502. Spots stored with only the first article are repaired when they are used.
- Updated: Alpine 3.25, modernc.org/sqlite 1.64.0 and minor npm updates.
