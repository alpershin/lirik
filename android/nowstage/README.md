# nowstage

A now playing stage for Android apps: art, song, progress, up next and live scrolling lyrics, drawn by the app itself
on any Canvas. One renderer, two hosts:

- **Android Auto** (`StageScreen`): a Car App Library screen that draws the stage straight onto the head unit's
  surface, so it is full-screen, animated and styled by us, not one of Google's fixed templates. Play/pause, previous,
  next and one host action sit in the action strip. By default the screen is a `NavigationTemplate` (the stage gets the
  whole app area); with `fullWidth = false` it is a `MapWithContentTemplate` with the host's panel beside it. Tapping the art plays/pauses, tapping the lyrics switches the mode.
- **Phone** (`StageView`): the same stage as a View.

The host app implements `NowSource`: its current `NowState` (track, lyrics with line times, up next, playing, position
at a moment so the stage can run the clock between updates), a way to observe changes, and what `Command`s do.

## Use it

Consumed as a Gradle composite build (no publishing): in the app's `settings.gradle.kts`

```kotlin
includeBuild(providers.gradleProperty("nowstage.dir").getOrElse("${System.getProperty("user.home")}/proj/nowstage"))
```

and `implementation("io.github.zcag.nowstage:stage:0.1")`. It brings `androidx.car.app:app` (1.9.0-alpha03) and adds
the `androidx.car.app.MAP_TEMPLATES` and `androidx.car.app.ACCESS_SURFACE` permissions to the app.

In a Car App Library app (any category; tested with `androidx.car.app.category.MEDIA` and `androidx.car.app.category.IOT`
on Android Auto 18.1), push
`StageScreen(carContext, source, extraActions)`. Android Auto 18.1 hands a media app the surface and accepts the
navigation template from it (tested on the desktop head unit at 480p, 720p and 1080p); the media card and the map stay
in their usual places. An IOT app gets the same (Wisp, 2026-12-03), so a host that is not a player itself needs no
MediaSession; while it is open the side column shows the map, the player's media card a tap away on the rail.

`StageView` follows its padding as the visible area, so a host can pad it for system bars or its own controls.

## Layout

Two modes, switched by tapping the lyrics and remembered per app (`StageMode`, in the app's `nowstage` preferences):
**Lyrics** (the default) puts a slim header on top (small art, title, artist and source, time, a hairline of progress)
and gives the lyrics the rest of the area, the current line up to a fifth of its height; **Song** is the layout below.
Lyrics mode falls back to Song while there are no lyrics to show (ads, talk, lyrics hidden).

Previews without a head unit: `./gradlew :stage:testReleaseUnitTest -Pnowstage.previews` draws both modes at car and
phone sizes into `stage/build/previews` (Robolectric's native graphics).

The stage lays itself out in the visible area the host reports: side by side (art and song left, lyrics right) when
the area is wider than 1.25:1, otherwise stacked (art and song on top, lyrics below). Text never goes below 11 to 24 dp
by role, whatever the area. Timed lyrics scroll to the current line with the line lit and its neighbours fading;
untimed lyrics scroll by how far into the track it is, unlit; without lyrics the stage shows the item's label and what
comes next. The background is the art blurred, with two slow-moving accent glows (the accent comes from the art's
palette unless the host gives one).

Frames: the car screen redraws about 60 times a second while a scroll or fade is in flight, otherwise about 11 times a
second (enough for the progress bar and the glow). It keeps its own timer rather than the phone's vsync (Choreographer):
once the app's own activity has been open and gone to the background, the phone stops sending it vsync, and the car
screen froze until the app came back to the front.
