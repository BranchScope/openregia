package org.openregia.app;

import android.content.Context;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.util.Locale;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/** The station this app belongs to. OpenRegia writes it in assets/station.json. */
final class Station {
    final String address, id, name;
    final int color;
    private final JSONObject texts;

    private Station(JSONObject o) {
        address = o.optString("address");
        id = o.optString("station");
        name = o.optString("name");
        color = (int) Long.parseLong("ff" + o.optString("color", "#111111").substring(1), 16);
        JSONObject all = o.optJSONObject("texts");
        JSONObject mine = all == null ? null : all.optJSONObject(Locale.getDefault().getLanguage());
        texts = mine != null ? mine : all != null ? all.optJSONObject("en") : null;
    }

    static Station of(Context c) {
        try (InputStream in = c.getAssets().open("station.json")) {
            return new Station(new JSONObject(new String(all(in, 1 << 20), StandardCharsets.UTF_8)));
        } catch (IOException | JSONException e) {
            throw new IllegalStateException(e);
        }
    }

    String text(String id) {
        return texts == null ? "" : texts.optString(id);
    }

    String page() {
        return address + "/" + id;
    }

    /** An address as the server writes it, whole. */
    String whole(String url) {
        return url.startsWith("/") ? address + url : url;
    }

    /** What is on air, and where to listen to it. */
    JSONObject now() throws IOException, JSONException {
        JSONObject o = new JSONObject(ask("/api/public/" + id + "/nowplaying"));
        return o.optJSONObject("nowplaying") != null ? o.getJSONObject("nowplaying") : o;
    }

    JSONArray podcasts() throws IOException, JSONException {
        return new JSONArray(ask("/api/public/" + id + "/podcasts"));
    }

    JSONArray episodes(String podcast) throws IOException, JSONException {
        return new JSONObject(ask("/api/public/" + id + "/podcasts/" + podcast)).getJSONArray("episodes");
    }

    String ask(String path) throws IOException {
        return new String(fetch(address + path, 4 << 20), StandardCharsets.UTF_8);
    }

    static byte[] fetch(String url, int most) throws IOException {
        HttpURLConnection c = (HttpURLConnection) new URL(url).openConnection();
        c.setConnectTimeout(10_000);
        c.setReadTimeout(15_000);
        try (InputStream in = c.getInputStream()) {
            return all(in, most);
        } finally {
            c.disconnect();
        }
    }

    private static byte[] all(InputStream in, int most) throws IOException {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        byte[] b = new byte[16384];
        for (int n; (n = in.read(b)) > 0; ) {
            out.write(b, 0, n);
            if (out.size() > most) throw new IOException("too much");
        }
        return out.toByteArray();
    }
}
