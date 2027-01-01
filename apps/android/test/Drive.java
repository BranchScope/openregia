package org.openregia.drive;

import android.app.Instrumentation;
import android.content.ComponentName;
import android.media.MediaMetadata;
import android.media.browse.MediaBrowser;
import android.media.session.MediaController;
import android.media.session.PlaybackState;
import android.os.Bundle;
import android.os.SystemClock;
import java.util.List;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import java.util.function.BooleanSupplier;

/** Does what a car does: looks at what there is to listen to, and plays it. */
public final class Drive extends Instrumentation {
    private final Bundle said = new Bundle();
    private final StringBuilder all = new StringBuilder();
    private String app;
    private MediaBrowser browser;
    private MediaController player;

    @Override
    public void onCreate(Bundle args) {
        app = args.getString("app");
        start();
    }

    private void note(String what, Object is) {
        all.append('\n').append(what).append(": ").append(is);
    }

    private boolean until(int seconds, BooleanSupplier f) {
        for (long end = SystemClock.elapsedRealtime() + seconds * 1000L; SystemClock.elapsedRealtime() < end; SystemClock.sleep(200)) if (f.getAsBoolean()) return true;
        return f.getAsBoolean();
    }

    private int state() {
        PlaybackState s = player.getPlaybackState();
        return s == null ? -1 : s.getState();
    }

    private String title() {
        MediaMetadata m = player.getMetadata();
        return m == null ? "" : m.getString(MediaMetadata.METADATA_KEY_TITLE);
    }

    private List<MediaBrowser.MediaItem> in(String id) throws InterruptedException {
        CountDownLatch done = new CountDownLatch(1);
        Object[] got = new Object[1];
        runOnMainSync(() -> browser.subscribe(id, new MediaBrowser.SubscriptionCallback() {
            @Override
            public void onChildrenLoaded(String of, List<MediaBrowser.MediaItem> l) {
                got[0] = l;
                done.countDown();
            }
        }));
        done.await(30, TimeUnit.SECONDS);
        @SuppressWarnings("unchecked") List<MediaBrowser.MediaItem> l = (List<MediaBrowser.MediaItem>) got[0];
        return l == null ? List.of() : l;
    }

    @Override
    public void onStart() {
        try {
            CountDownLatch there = new CountDownLatch(1);
            runOnMainSync(() -> {
                browser = new MediaBrowser(getContext(), new ComponentName(app, "org.openregia.app.Radio"), new MediaBrowser.ConnectionCallback() {
                    @Override
                    public void onConnected() {
                        there.countDown();
                    }
                }, null);
                browser.connect();
            });
            note("connected", there.await(20, TimeUnit.SECONDS));
            List<MediaBrowser.MediaItem> root = in(browser.getRoot());
            for (MediaBrowser.MediaItem i : root) note("item", i.getDescription().getTitle() + " | " + i.getMediaId() + " | " + (i.isPlayable() ? "plays" : "opens"));
            runOnMainSync(() -> player = new MediaController(getContext(), browser.getSessionToken()));
            player.getTransportControls().playFromMediaId(root.get(0).getMediaId(), null);
            note("live plays", until(40, () -> state() == PlaybackState.STATE_PLAYING));
            SystemClock.sleep(4000);
            note("live title", title());
            player.getTransportControls().stop();
            note("live stops", until(10, () -> state() == PlaybackState.STATE_STOPPED));
            player.getTransportControls().playFromSearch("something", null);
            note("voice plays", until(40, () -> state() == PlaybackState.STATE_PLAYING));
            if (root.size() > 1) {
                List<MediaBrowser.MediaItem> l = in(root.get(1).getMediaId());
                note("episodes", l.size() + " " + l.get(0).getDescription().getTitle());
                player.getTransportControls().playFromMediaId(l.get(0).getMediaId(), null);
                note("episode plays", until(40, () -> state() == PlaybackState.STATE_PLAYING && title().equals(String.valueOf(l.get(0).getDescription().getTitle()))));
                player.getTransportControls().seekTo(20_000);
                note("episode moves", until(15, () -> player.getPlaybackState().getPosition() >= 20_000));
                player.getTransportControls().pause();
                note("episode waits", until(10, () -> state() == PlaybackState.STATE_PAUSED));
                player.getTransportControls().play();
                note("episode goes on", until(10, () -> state() == PlaybackState.STATE_PLAYING));
            }
            player.getTransportControls().stop();
            note("the end", until(10, () -> state() == PlaybackState.STATE_STOPPED));
        } catch (Throwable e) {
            note("broken", android.util.Log.getStackTraceString(e));
        }
        said.putString("drive", all.toString());
        finish(0, said);
    }
}
