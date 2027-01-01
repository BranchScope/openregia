package org.openregia.app;

import android.Manifest;
import android.app.Activity;
import android.content.ActivityNotFoundException;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.graphics.Color;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowInsets;
import android.view.WindowManager;
import android.webkit.PermissionRequest;
import android.webkit.ValueCallback;
import android.webkit.WebChromeClient;
import android.webkit.WebMessage;
import android.webkit.WebMessagePort;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.TextView;
import org.json.JSONException;
import org.json.JSONObject;

/** The page of the station, full screen. What it plays is played by {@link Radio}, which goes on when the page is closed. */
public final class Main extends Activity implements Radio.Ear {
    private static final int MICROPHONE = 1, FILE = 2;
    private Station station;
    private FrameLayout root;
    private WebView web;
    private View lost;
    private WebMessagePort port;
    private PermissionRequest asked;
    private ValueCallback<Uri[]> files;
    private boolean failed;
    private int shade;
    private final Asks asks = new Asks();

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        station = Station.of(this);
        root = new FrameLayout(this);
        root.setOnApplyWindowInsetsListener((v, in) -> {
            if (Build.VERSION.SDK_INT >= 30) {
                android.graphics.Insets i = in.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout() | WindowInsets.Type.ime());
                v.setPadding(i.left, i.top, i.right, i.bottom);
            } else v.setPadding(in.getSystemWindowInsetLeft(), in.getSystemWindowInsetTop(), in.getSystemWindowInsetRight(), in.getSystemWindowInsetBottom());
            return in;
        });
        paint(station.color);
        web = new WebView(this);
        web.setBackgroundColor(Color.TRANSPARENT);
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setMediaPlaybackRequiresUserGesture(false);
        s.setAllowFileAccess(false);
        s.setUserAgentString(s.getUserAgentString() + " OpenRegiaApp/" + version() + (fromStore() ? " store" : ""));
        web.setWebViewClient(new Pages());
        web.setWebChromeClient(asks);
        web.setDownloadListener((url, agent, how, type, length) -> outside(Uri.parse(url)));
        root.addView(web, new FrameLayout.LayoutParams(-1, -1));
        root.addView(lost = noConnection(), new FrameLayout.LayoutParams(-1, -1));
        setContentView(root);
        if (Build.VERSION.SDK_INT >= 33) getOnBackInvokedDispatcher().registerOnBackInvokedCallback(0, this::back);
        if (state == null || web.restoreState(state) == null) web.loadUrl(station.page());
        fromVoice(getIntent());
    }

    private long version() {
        try {
            return getPackageManager().getPackageInfo(getPackageName(), 0).versionCode;
        } catch (PackageManager.NameNotFoundException e) {
            return 0;
        }
    }

    /** A store keeps the app up to date by itself. */
    private boolean fromStore() {
        String who = getPackageManager().getInstallerPackageName(getPackageName());
        return who != null && !who.contains("packageinstaller") && !who.contains("browser") && !who.contains("chrome");
    }

    /** "Play …" said to the phone. */
    private void fromVoice(Intent i) {
        if (i != null && "android.media.action.MEDIA_PLAY_FROM_SEARCH".equals(i.getAction())) startService(new Intent(this, Radio.class).setAction(Radio.LIVE));
    }

    @Override
    protected void onNewIntent(Intent i) {
        super.onNewIntent(i);
        fromVoice(i);
    }

    @Override
    protected void onStart() {
        super.onStart();
        Radio.ear = this;
        hear(Radio.state());
    }

    @Override
    protected void onStop() {
        super.onStop();
        web.evaluateJavascript("document.querySelectorAll('video').forEach(v => v.pause())", null); // the radio goes on, a video nobody watches does not
    }

    @Override
    protected void onSaveInstanceState(Bundle out) {
        super.onSaveInstanceState(out);
        web.saveState(out);
    }

    @Override
    protected void onDestroy() {
        if (Radio.ear == this) Radio.ear = null;
        root.removeView(web);
        web.destroy();
        super.onDestroy();
    }

    @Override
    public void onBackPressed() {
        back();
    }

    private void back() {
        if (asks.film != null) asks.onHideCustomView();
        else if (web.canGoBack()) web.goBack();
        else moveTaskToBack(true); // the radio goes on, and the page is there when they come back
    }

    private void outside(Uri u) {
        try {
            startActivity(new Intent(Intent.ACTION_VIEW, u).addCategory(Intent.CATEGORY_BROWSABLE));
        } catch (ActivityNotFoundException e) {
            // nothing on this phone opens it
        }
    }

    /** The color around the page, and the icons of the system that can be read on it. */
    private void paint(int color) {
        shade = color;
        root.setBackgroundColor(color);
        boolean light = (Color.red(color) * 299 + Color.green(color) * 587 + Color.blue(color) * 114) / 1000 > 140;
        View v = getWindow().getDecorView();
        int dark = View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR | (Build.VERSION.SDK_INT >= 26 ? View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR : 0);
        v.setSystemUiVisibility(light ? dark : 0);
        getWindow().setStatusBarColor(color);
        getWindow().setNavigationBarColor(Build.VERSION.SDK_INT >= 26 || !light ? color : Color.BLACK);
    }

    private View noConnection() {
        LinearLayout l = new LinearLayout(this);
        l.setOrientation(LinearLayout.VERTICAL);
        l.setGravity(Gravity.CENTER);
        l.setBackgroundColor(Color.BLACK);
        TextView t = new TextView(this);
        t.setText(station.text("the_station_does_not_answer_check_the_connection"));
        t.setTextColor(Color.WHITE);
        t.setTextSize(18);
        t.setGravity(Gravity.CENTER);
        int p = (int) (24 * getResources().getDisplayMetrics().density);
        t.setPadding(p, p, p, p);
        Button b = new Button(this);
        b.setText(station.text("try_again"));
        b.setOnClickListener(v -> again());
        l.addView(t, new LinearLayout.LayoutParams(-1, -2));
        l.addView(b, new LinearLayout.LayoutParams(-2, -2));
        l.setVisibility(View.GONE);
        return l;
    }

    private void again() {
        failed = false;
        if (web.getUrl() == null || web.getUrl().startsWith("about:")) web.loadUrl(station.page());
        else web.reload();
    }

    /** Tells the page how the player is doing. */
    @Override
    public void hear(JSONObject e) {
        if (port != null && e != null) port.postMessage(new WebMessage(e.toString()));
    }

    private void heard(String said) {
        try {
            JSONObject o = new JSONObject(said);
            if ("color".equals(o.optString("do"))) paint((int) Long.parseLong("ff" + o.getString("color").substring(1), 16));
            else startService(new Intent(this, Radio.class).setAction(Radio.DO).putExtra("what", said));
        } catch (JSONException | RuntimeException e) {
            // the page is newer than the app
        }
    }

    private final class Pages extends WebViewClient {
        @Override
        public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest r) {
            Uri u = r.getUrl();
            if (!r.isForMainFrame() || mine(u)) return false;
            outside(u);
            return true;
        }

        private boolean mine(Uri u) {
            Uri a = Uri.parse(station.address);
            return a.getHost() != null && a.getHost().equals(u.getHost()) && a.getPort() == u.getPort();
        }

        @Override
        public void onPageFinished(WebView v, String url) {
            lost.setVisibility(failed ? View.VISIBLE : View.GONE);
            if (failed || !mine(Uri.parse(url))) return;
            // Only the page itself gets the other end, and only if it is of the station.
            WebMessagePort[] p = v.createWebMessageChannel();
            p[0].setWebMessageCallback(new WebMessagePort.WebMessageCallback() {
                @Override
                public void onMessage(WebMessagePort from, WebMessage m) {
                    heard(m.getData());
                }
            });
            if (port != null) port.close();
            port = p[0];
            v.postWebMessage(new WebMessage("openregia-app", new WebMessagePort[] {p[1]}), Uri.parse(station.address));
            hear(Radio.state());
        }

        @Override
        public void onReceivedError(WebView v, WebResourceRequest r, WebResourceError e) {
            if (!r.isForMainFrame()) return;
            failed = true;
            lost.setVisibility(View.VISIBLE);
        }
    }

    private final class Asks extends WebChromeClient {
        private View film;
        private CustomViewCallback filmOver;

        /** A video that takes the whole screen. */
        @Override
        public void onShowCustomView(View v, CustomViewCallback over) {
            film = v;
            filmOver = over;
            v.setBackgroundColor(Color.BLACK);
            addContentView(v, new FrameLayout.LayoutParams(-1, -1));
            getWindow().getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_FULLSCREEN | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION | View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY);
            getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        }

        @Override
        public void onHideCustomView() {
            if (film == null) return;
            ((ViewGroup) film.getParent()).removeView(film);
            film = null;
            filmOver.onCustomViewHidden();
            getWindow().clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
            paint(shade);
        }

        @Override
        public void onPermissionRequest(PermissionRequest r) {
            boolean sound = r.getResources().length == 1 && PermissionRequest.RESOURCE_AUDIO_CAPTURE.equals(r.getResources()[0]);
            if (!sound || !Uri.parse(station.address).getHost().equals(r.getOrigin().getHost())) r.deny();
            else if (checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED) r.grant(r.getResources());
            else {
                asked = r;
                requestPermissions(new String[] {Manifest.permission.RECORD_AUDIO}, MICROPHONE);
            }
        }

        @Override
        public boolean onShowFileChooser(WebView v, ValueCallback<Uri[]> to, FileChooserParams how) {
            if (files != null) files.onReceiveValue(null);
            files = to;
            try {
                startActivityForResult(how.createIntent(), FILE);
            } catch (ActivityNotFoundException e) {
                files = null;
                return false;
            }
            return true;
        }
    }

    @Override
    public void onRequestPermissionsResult(int code, String[] what, int[] given) {
        if (code != MICROPHONE || asked == null) return;
        if (given.length > 0 && given[0] == PackageManager.PERMISSION_GRANTED) asked.grant(asked.getResources());
        else asked.deny();
        asked = null;
    }

    @Override
    protected void onActivityResult(int code, int result, Intent data) {
        if (code != FILE || files == null) return;
        files.onReceiveValue(WebChromeClient.FileChooserParams.parseResult(result, data));
        files = null;
    }
}
