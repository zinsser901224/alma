# 896: Back went to the page behind Settings

2027-01-02 · GitHub: #1417 · Android

## What happened

On the phone, pick another computer in Settings and press Back. Settings
stayed up. The page under it went back instead, one page for each press, out
of sight, and Settings could only be dragged away.

Android asks the Back handler that was put in last. Settings sits above the
page, so its handler normally is the last. Picking a computer builds the page
under it again for that computer, and the new page's handlers then came last.

## Why it took long to see

The report is exact, and the steps worked every time on the emulator, in this
version and in the one of that day. `PageLayers.host` draws a sheet in the
page's own window only on a device without a hardware keyboard; with one, the
sheet is a window of its own, which gets Back by itself. The stock emulator
says it has a keyboard (`hw.keyboard = yes`), so it never ran the code a phone
runs.

## Fix

`BackAhead` (design/BackAhead.kt) puts the handlers of Settings in again when
the page under it is built for another computer.

## Checks

An emulator with `hw.keyboard = no`, two paired computers, on a phone's screen
and a tablet's, by gesture and by key. 11.71: Settings stays and the page
behind it goes back. Now: the first Back closes Settings.

## Lesson

Try phone reports on an emulator that is like a phone: `hw.keyboard = no`.
`adb shell dumpsys activity | grep qwerty` tells which one is running.
