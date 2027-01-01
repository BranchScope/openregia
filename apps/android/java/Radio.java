package org.openregia.app;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.drawable.Icon;
import android.media.AudioAttributes;
import android.media.AudioFocusRequest;
import android.media.AudioManager;
import android.media.MediaDescription;
import android.media.MediaMetadata;
import android.media.MediaPlayer;
import android.media.browse.MediaBrowser.MediaItem;
import android.media.session.MediaSession;
import android.media.session.PlaybackState;
import android.net.ConnectivityManager;
import android.net.Network;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.os.PowerManager;
import android.os.SystemClock;
import android.service.media.MediaBrowserService;
import java.io.IOException;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.regex.Matcher;
import java.util.regex.Pattern;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/** Plays the station: with the phone locked, from the headphones, from the notification and in the car. */
public final class Radio extends MediaBrowserService implements AudioManager.OnAudioFocusChangeListener {
    /** Plays what is on air. */
    static final String LIVE = "live";
    /** Does what the page asks, which is in "what". */
    static final String DO = "do";
    private static final String STOP = "stop", HOLD = "hold", GO = "go", ROOT = "root", PODCAST = "podcast/";
    private static final int NOTE = 1;
    private static final Pattern FROM = Pattern.compile("\\bfrom=(\\d+)");

    /** Who wants to know how it goes. */
    interface Ear {
        void hear(JSONObject event);
    }

    static Ear ear;
    private static JSONObject last;

    private enum State {
        OFF, WAIT, ON, PAUSED
    }

    /** What plays: the live stream, or a file. */
    private static final class Piece {
        String url = "", title = "", artist = "", art = "";
        boolean live;
        /** The number that the page gave it. Zero: nobody asked from the page. */
        long id;
        /** Milliseconds heard before the line dropped, for what begins at a moment of the past. */
        long before;
    }

    private final Handler hand = new Handler(Looper.getMainLooper());
    private final ExecutorService far = Executors.newSingleThreadExecutor();
    private final Runnable open = this::open, look = this::look, ask = this::ask, sleep = this::sleep;
    private final BroadcastReceiver unplugged = new BroadcastReceiver() {
        @Override
        public void onReceive(Context c, Intent i) {
            pause();
        }
    };
    private final ConnectivityManager.NetworkCallback net = new ConnectivityManager.NetworkCallback() {
        @Override
        public void onAvailable(Network n) {
            hand.post(() -> {
                if (tries > 0 && state == State.WAIT) soon(0);
            });
        }
    };
    private Station station;
    private MediaSession session;
    private AudioManager sound;
    private AudioFocusRequest focus;
    private MediaPlayer player;
    private State state = State.OFF;
    private Piece piece = new Piece();
    /** The address of the server that steps in, if there is one. */
    private String standby = "";
    private int tries;
    private long seen, seenAt;
    /** Something else took the sound for a moment: a call, a voice that gives directions. */
    private boolean held;
    private float volume = 1;
    private String shown = "";
    private Bitmap art;

    @Override
    public void onCreate() {
        super.onCreate();
        station = Station.of(this);
        sound = (AudioManager) getSystemService(AUDIO_SERVICE);
        session = new MediaSession(this, "OpenRegia");
        session.setCallback(new Asked());
        session.setSessionActivity(PendingIntent.getActivity(this, 0, new Intent(this, Main.class), PendingIntent.FLAG_IMMUTABLE));
        setSessionToken(session.getSessionToken());
        if (Build.VERSION.SDK_INT >= 26) {
            NotificationChannel c = new NotificationChannel("radio", station.name, NotificationManager.IMPORTANCE_LOW);
            c.setShowBadge(false);
            ((NotificationManager) getSystemService(NOTIFICATION_SERVICE)).createNotificationChannel(c);
        }
        registerReceiver(unplugged, new IntentFilter(AudioManager.ACTION_AUDIO_BECOMING_NOISY));
        if (Build.VERSION.SDK_INT >= 24) ((ConnectivityManager) getSystemService(CONNECTIVITY_SERVICE)).registerDefaultNetworkCallback(net);
        tell(State.OFF);
    }

    @Override
    public void onDestroy() {
        end();
        tell(State.OFF);
        unregisterReceiver(unplugged);
        ((ConnectivityManager) getSystemService(CONNECTIVITY_SERVICE)).unregisterNetworkCallback(net);
        hand.removeCallbacksAndMessages(null);
        far.shutdownNow();
        session.release();
        super.onDestroy();
    }

    @Override
    public int onStartCommand(Intent i, int flags, int id) {
        String what = i == null ? null : i.getAction();
        if (LIVE.equals(what)) live();
        else if (STOP.equals(what)) stop();
        else if (HOLD.equals(what)) pause();
        else if (GO.equals(what)) go();
        else if (DO.equals(what)) {
            try {
                obey(new JSONObject(i.getStringExtra("what")));
            } catch (JSONException e) {
                // the page is newer than the app
            }
        }
        if (state == State.OFF) stopSelf(id);
        return START_NOT_STICKY;
    }

    private void obey(JSONObject o) throws JSONException {
        switch (o.getString("do")) {
            case "play": {
                Piece p = new Piece();
                p.url = station.whole(o.getString("url"));
                p.live = o.optBoolean("live", true);
                p.id = o.optLong("id");
                p.title = o.optString("title");
                p.artist = o.optString("artist");
                p.art = o.optString("art");
                standby = o.optString("standby");
                play(p);
                break;
            }
            case "pause":
                pause();
                break;
            case "resume":
                resume();
                break;
            case "stop":
                stop();
                break;
            case "seek":
                if (player != null && !piece.live && state != State.WAIT) player.seekTo((int) (o.getDouble("at") * 1000));
                break;
            case "sleep":
                hand.removeCallbacks(sleep);
                if (!o.isNull("at")) hand.postDelayed(sleep, Math.max(0, o.getLong("at") - System.currentTimeMillis()));
                break;
            case "volume":
                volume = (float) o.getDouble("volume");
                if (player != null) player.setVolume(volume, volume);
                break;
            default:
        }
    }

    // ------------------------------------------------------------ playing

    private void play(Piece p) {
        piece = p;
        tries = 0;
        held = false;
        shown = "";
        if (!focus()) {
            stop();
            return;
        }
        begin();
        session.setActive(true);
        art = null;
        title(p.title.isEmpty() ? station.name : p.title, p.artist.isEmpty() ? station.name : p.artist, p.art);
        tell(State.WAIT);
        open();
        hand.removeCallbacks(look);
        hand.postDelayed(look, 2000);
        hand.removeCallbacks(ask);
        if (p.live) hand.post(ask);
    }

    /** The service has to go on when whoever asked for it, such as a car, goes away. */
    private void begin() {
        Intent i = new Intent(this, Radio.class);
        try {
            if (Build.VERSION.SDK_INT >= 26) startForegroundService(i);
            else startService(i);
        } catch (RuntimeException e) {
            // not from the background: then it lasts as long as who asked
        }
    }

    /** Plays what is on air, asking the server where it is: nobody opened the page yet. */
    private void live() {
        if (piece.live && !piece.url.isEmpty()) {
            Piece p = new Piece();
            p.url = piece.url;
            p.live = true;
            play(p);
            return;
        }
        tell(State.WAIT);
        note();
        far.execute(() -> {
            Piece p = new Piece();
            p.live = true;
            try {
                JSONObject now = station.now();
                p.url = station.whole(now.optString("listen_url"));
                JSONArray l = now.optJSONArray("mounts");
                for (int i = 0; l != null && i < l.length(); i++) {
                    JSONObject m = l.getJSONObject(i);
                    if (m.optBoolean("is_default") && !"flac".equals(m.optString("format"))) p.url = station.whole(m.getString("url"));
                }
                hand.post(() -> play(p));
            } catch (IOException | JSONException | RuntimeException e) {
                hand.postDelayed(() -> {
                    if (state == State.WAIT && piece.url.isEmpty()) live();
                }, 5000);
            }
        });
    }

    private void open() {
        end();
        MediaPlayer p = new MediaPlayer();
        player = p;
        p.setAudioAttributes(new AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA).setContentType(AudioAttributes.CONTENT_TYPE_MUSIC).build());
        p.setWakeMode(this, PowerManager.PARTIAL_WAKE_LOCK);
        p.setVolume(volume, volume);
        p.setOnPreparedListener(x -> {
            if (player != x) return;
            x.start();
            seen = -1;
            seenAt = SystemClock.elapsedRealtime();
            if (!piece.live) tries = 0;
            tell(State.ON);
        });
        p.setOnInfoListener((x, what, more) -> {
            if (player == x && what == MediaPlayer.MEDIA_INFO_BUFFERING_START) tell(State.WAIT);
            if (player == x && what == MediaPlayer.MEDIA_INFO_BUFFERING_END) tell(State.ON);
            return true;
        });
        p.setOnErrorListener((x, what, more) -> {
            if (player == x) fell();
            return true;
        });
        p.setOnCompletionListener(x -> {
            if (player != x) return;
            if (piece.live) fell();
            else {
                say("ended");
                stop();
            }
        });
        try {
            p.setDataSource(this, Uri.parse(where()));
            p.prepareAsync();
        } catch (IOException | RuntimeException e) {
            fell();
        }
    }

    /** After three attempts in a row it tries the two servers in turn. */
    private String where() {
        Uri u = Uri.parse(piece.url);
        boolean other = piece.live && !standby.isEmpty() && tries >= 3 && tries % 2 == 1;
        return other ? standby + u.getEncodedPath() + (u.getEncodedQuery() == null ? "" : "?" + u.getEncodedQuery()) : piece.url;
    }

    /** Lowers the sound over five seconds, then stops. */
    private void sleep() {
        for (int i = 1; i <= 20; i++) {
            float v = volume * (20 - i) / 20;
            hand.postDelayed(() -> {
                if (player != null) player.setVolume(v, v);
            }, i * 250L);
        }
        hand.postDelayed(this::stop, 5250);
    }

    /** The line dropped: again, waiting a little longer every time. */
    private void fell() {
        Matcher m = FROM.matcher(piece.url);
        if (seen > 0 && m.find()) { // it goes on from here
            piece.url = m.replaceFirst("from=" + (Long.parseLong(m.group(1)) + seen));
            piece.before += seen;
            seen = -1;
        }
        end();
        tell(State.WAIT);
        soon((long) (Math.min(15_000, 800 * Math.pow(2, tries++)) * (0.75 + Math.random() / 2)));
    }

    private void soon(long wait) {
        hand.removeCallbacks(open);
        hand.postDelayed(open, wait);
    }

    private void end() {
        hand.removeCallbacks(open);
        if (player == null) return;
        MediaPlayer p = player;
        player = null;
        p.release();
    }

    /** Every now and then: connected but silent means starting again. */
    private void look() {
        if (state == State.OFF) return;
        hand.postDelayed(look, piece.live ? 3000 : 1000);
        if (player == null || state == State.PAUSED) return;
        long now = SystemClock.elapsedRealtime(), at = state == State.ON ? player.getCurrentPosition() : seen;
        if (at != seen) {
            seen = at;
            seenAt = now;
            if (piece.live) tries = 0;
            say("time");
        } else if (now - seenAt > 15_000) fell();
    }

    private void pause() {
        if (piece.live) stop();
        else if (state == State.ON && player != null) {
            player.pause();
            tell(State.PAUSED);
        }
    }

    private void go() {
        if (state == State.PAUSED) resume();
        else if (state == State.OFF) live();
    }

    private void resume() {
        if (state == State.PAUSED && player != null && focus()) {
            player.start();
            seenAt = SystemClock.elapsedRealtime();
            tell(State.ON);
        }
    }

    private void stop() {
        held = false;
        hand.removeCallbacks(sleep);
        end();
        hand.removeCallbacks(look);
        hand.removeCallbacks(ask);
        if (focus != null && Build.VERSION.SDK_INT >= 26) sound.abandonAudioFocusRequest(focus);
        else sound.abandonAudioFocus(this);
        tell(State.OFF);
        stopSelf();
    }

    private boolean focus() {
        int r;
        if (Build.VERSION.SDK_INT >= 26) {
            if (focus == null) focus = new AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN)
                .setAudioAttributes(new AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA).setContentType(AudioAttributes.CONTENT_TYPE_MUSIC).build())
                .setOnAudioFocusChangeListener(this, hand).build();
            r = sound.requestAudioFocus(focus);
        } else r = sound.requestAudioFocus(this, AudioManager.STREAM_MUSIC, AudioManager.AUDIOFOCUS_GAIN);
        return r == AudioManager.AUDIOFOCUS_REQUEST_GRANTED;
    }

    @Override
    public void onAudioFocusChange(int how) {
        if (how == AudioManager.AUDIOFOCUS_LOSS) {
            if (piece.live) stop();
            else pause();
        } else if (how == AudioManager.AUDIOFOCUS_LOSS_TRANSIENT && (state == State.ON || state == State.WAIT)) {
            held = true;
            if (piece.live) {
                end();
                tell(State.WAIT);
            } else pause();
        } else if (how == AudioManager.AUDIOFOCUS_GAIN && held) {
            held = false;
            if (piece.live) open();
            else resume();
        }
    }

    // ------------------------------------------------------------ telling

    /** How the player is doing, for a page that has just opened. */
    static JSONObject state() {
        return last;
    }

    private void tell(State s) {
        boolean changed = s != state;
        state = s;
        long can = PlaybackState.ACTION_PLAY | PlaybackState.ACTION_PLAY_PAUSE | PlaybackState.ACTION_STOP | PlaybackState.ACTION_PLAY_FROM_MEDIA_ID | PlaybackState.ACTION_PLAY_FROM_SEARCH;
        if (s == State.ON || s == State.WAIT) can |= PlaybackState.ACTION_PAUSE;
        if (!piece.live && s != State.OFF) can |= PlaybackState.ACTION_SEEK_TO;
        int how = s == State.ON ? PlaybackState.STATE_PLAYING : s == State.WAIT ? PlaybackState.STATE_BUFFERING : s == State.PAUSED ? PlaybackState.STATE_PAUSED : PlaybackState.STATE_STOPPED;
        session.setPlaybackState(new PlaybackState.Builder().setActions(can).setState(how, piece.live ? PlaybackState.PLAYBACK_POSITION_UNKNOWN : at(), s == State.ON ? 1 : 0).build());
        if (s == State.OFF) {
            stopForeground(true);
            session.setActive(false);
        } else note();
        if (changed) say(s == State.ON ? "playing" : s == State.WAIT ? "waiting" : s == State.PAUSED ? "pause" : "off");
    }

    private long at() {
        return player != null && state != State.WAIT ? player.getCurrentPosition() : 0;
    }

    private void say(String what) {
        try {
            JSONObject o = new JSONObject().put("event", what).put("id", piece.id).put("live", piece.live).put("url", piece.url);
            if (player != null && state != State.WAIT) {
                o.put("at", (piece.before + at()) / 1000.0);
                if (!piece.live) o.put("length", player.getDuration() / 1000.0);
            }
            if (!piece.live) o.put("title", piece.title).put("artist", piece.artist).put("art", piece.art);
            if (!"time".equals(what) && !"ended".equals(what)) last = o;
            if (ear != null) ear.hear(o);
        } catch (JSONException e) {
            throw new IllegalStateException(e);
        }
    }

    /** While it plays: the track on air, every quarter of a minute. */
    private void ask() {
        if (state == State.OFF || !piece.live) return;
        hand.postDelayed(ask, 15_000);
        far.execute(() -> {
            try {
                JSONObject now = station.now(), t = now.optJSONObject("now"), dj = now.optJSONObject("live");
                String artist = t == null ? "" : t.optString("artist");
                if (dj != null && dj.optBoolean("active") && artist.isEmpty()) artist = dj.optString("streamer");
                String title = t == null ? "" : t.optString("title"), by = artist, cover = t == null ? "" : t.optString("art");
                hand.post(() -> {
                    if (state != State.OFF && piece.live) title(title.isEmpty() ? station.name : title, by.isEmpty() ? station.name : by, cover);
                });
            } catch (IOException | JSONException e) {
                // the next time
            }
        });
    }

    private void title(String title, String artist, String cover) {
        String all = title + "\n" + artist + "\n" + cover;
        if (all.equals(shown)) return;
        shown = all;
        show(title, artist);
        if (cover.isEmpty()) return;
        far.execute(() -> {
            try {
                byte[] b = Station.fetch(station.whole(cover), 6 << 20);
                BitmapFactory.Options o = new BitmapFactory.Options();
                o.inJustDecodeBounds = true;
                BitmapFactory.decodeByteArray(b, 0, b.length, o);
                o.inSampleSize = Math.max(1, Integer.highestOneBit(Math.max(1, Math.max(o.outWidth, o.outHeight) / 512)));
                o.inJustDecodeBounds = false;
                Bitmap x = BitmapFactory.decodeByteArray(b, 0, b.length, o);
                hand.post(() -> {
                    if (!all.equals(shown)) return;
                    art = x;
                    show(title, artist);
                });
            } catch (IOException | RuntimeException e) {
                // without a picture
            }
        });
    }

    private void show(String title, String artist) {
        MediaMetadata.Builder m = new MediaMetadata.Builder().putString(MediaMetadata.METADATA_KEY_TITLE, title).putString(MediaMetadata.METADATA_KEY_ARTIST, artist).putString(MediaMetadata.METADATA_KEY_ALBUM, station.name);
        if (art != null) m.putBitmap(MediaMetadata.METADATA_KEY_ALBUM_ART, art);
        if (piece.live) m.putLong(MediaMetadata.METADATA_KEY_DURATION, -1);
        session.setMetadata(m.build());
        if (state != State.OFF) note();
    }

    /** The notification, which also keeps the radio alive with the phone locked. */
    private void note() {
        MediaMetadata m = session.getController().getMetadata();
        boolean plays = state == State.ON || state == State.WAIT;
        String does = !plays ? GO : piece.live ? STOP : HOLD;
        PendingIntent tap = PendingIntent.getActivity(this, 0, new Intent(this, Main.class), PendingIntent.FLAG_IMMUTABLE);
        PendingIntent button = PendingIntent.getService(this, plays ? 1 : 2, new Intent(this, Radio.class).setAction(does), PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        Notification.Builder b = Build.VERSION.SDK_INT >= 26 ? new Notification.Builder(this, "radio") : new Notification.Builder(this);
        b.setSmallIcon(R.drawable.note).setContentIntent(tap).setVisibility(Notification.VISIBILITY_PUBLIC).setShowWhen(false).setOngoing(plays).setCategory(Notification.CATEGORY_TRANSPORT)
            .setContentTitle(m == null ? station.name : m.getString(MediaMetadata.METADATA_KEY_TITLE)).setContentText(m == null ? "" : m.getString(MediaMetadata.METADATA_KEY_ARTIST)).setLargeIcon(art)
            .addAction(new Notification.Action.Builder(Icon.createWithResource(this, !plays ? R.drawable.play : piece.live ? R.drawable.stop : R.drawable.pause), station.text(!plays ? "listen" : piece.live ? "stop" : "pause"), button).build())
            .setStyle(new Notification.MediaStyle().setMediaSession(session.getSessionToken()).setShowActionsInCompactView(0));
        try {
            startForeground(NOTE, b.build());
        } catch (RuntimeException e) {
            // Android refuses it to who starts from the background: what is connected, a car, keeps it alive
        }
    }

    // ------------------------------------------------------------ the headphones, the notification, the car

    private final class Asked extends MediaSession.Callback {
        @Override
        public void onPlay() {
            go();
        }

        @Override
        public void onPause() {
            pause();
        }

        @Override
        public void onStop() {
            Radio.this.stop();
        }

        @Override
        public void onSeekTo(long at) {
            if (player != null && !piece.live) player.seekTo((int) at);
        }

        @Override
        public void onPlayFromSearch(String said, Bundle more) {
            live();
        }

        @Override
        public void onPlayFromMediaId(String id, Bundle more) {
            if (!id.startsWith("{")) {
                live();
                return;
            }
            try {
                obey(new JSONObject(id));
            } catch (JSONException e) {
                live();
            }
        }
    }

    @Override
    public BrowserRoot onGetRoot(String who, int uid, Bundle hints) {
        return new BrowserRoot(ROOT, null);
    }

    @Override
    public void onLoadChildren(String of, Result<List<MediaItem>> to) {
        to.detach();
        far.execute(() -> {
            List<MediaItem> l = new ArrayList<>();
            try {
                if (ROOT.equals(of)) {
                    Uri icon = Uri.parse("android.resource://" + getPackageName() + "/" + R.drawable.icon_front);
                    l.add(new MediaItem(new MediaDescription.Builder().setMediaId(LIVE).setTitle(station.name).setSubtitle(station.text("on_air_now")).setIconUri(icon).build(), MediaItem.FLAG_PLAYABLE));
                    JSONArray p = station.podcasts();
                    for (int i = 0; i < p.length(); i++) {
                        JSONObject o = p.getJSONObject(i);
                        l.add(new MediaItem(about(PODCAST + o.getInt("id"), o.optString("title"), o.optString("author"), o.optString("art")), MediaItem.FLAG_BROWSABLE));
                    }
                } else if (of.startsWith(PODCAST)) {
                    JSONArray e = station.episodes(of.substring(PODCAST.length()));
                    for (int i = 0; i < Math.min(50, e.length()); i++) {
                        JSONObject x = e.getJSONObject(i);
                        JSONObject play = new JSONObject().put("do", "play").put("live", false).put("url", x.getString("audio")).put("title", x.optString("title")).put("art", x.optString("art"));
                        l.add(new MediaItem(about(play.toString(), x.optString("title"), station.name, x.optString("art")), MediaItem.FLAG_PLAYABLE));
                    }
                }
            } catch (IOException | JSONException e) {
                // what is there so far
            }
            to.sendResult(l);
        });
    }

    private MediaDescription about(String id, String title, String by, String art) {
        MediaDescription.Builder b = new MediaDescription.Builder().setMediaId(id).setTitle(title).setSubtitle(by);
        if (!art.isEmpty()) b.setIconUri(Uri.parse(station.whole(art)));
        return b.build();
    }
}
