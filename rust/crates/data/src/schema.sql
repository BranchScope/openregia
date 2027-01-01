-- The whole database. What a version adds goes here, and nothing is ever taken away: see schema.rs.
CREATE TABLE alarms (
    id bigserial,
    station_id bigint,
    endpoint text,
    key text,
    auth text,
    locale text,
    clock bigint,
    days jsonb,
    timezone text,
    rang timestamp with time zone,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE analytics (
    id bigserial,
    station_id bigint,
    period text,
    moment timestamp with time zone,
    min bigint,
    max bigint,
    avg numeric,
    unique_listeners bigint,
    samples bigint,
    PRIMARY KEY (id)
);
CREATE TABLE announcements (
    id bigserial,
    station_id bigint,
    name text,
    minute bigint,
    days jsonb,
    start_time bigint,
    end_time bigint,
    voice text,
    speed numeric,
    text text,
    city text,
    lat numeric,
    lon numeric,
    cities jsonb,
    is_enabled boolean,
    feeds jsonb,
    news_count bigint,
    news_more boolean,
    intro_id bigint,
    bed_id bigint,
    PRIMARY KEY (id)
);
CREATE TABLE api_keys (
    id text NOT NULL,
    user_id bigint,
    hash text,
    comment text,
    created_at timestamp with time zone,
    last_used timestamp with time zone,
    expires_at timestamp with time zone,
    limits jsonb,
    sealed text DEFAULT '',
    PRIMARY KEY (id)
);
CREATE TABLE audit_logs (
    id bigserial,
    created_at timestamp with time zone,
    user_id bigint,
    user_name text,
    operation text,
    class text,
    target_id text,
    target text,
    station_id bigint,
    changes jsonb,
    change bigint,
    access text,
    undone_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE automations (
    id bigserial,
    station_id bigint,
    name text,
    is_enabled boolean,
    trigger text,
    listeners bigint,
    clock bigint,
    days jsonb,
    pause bigint,
    "then" jsonb,
    last_run timestamp with time zone,
    last_error text,
    PRIMARY KEY (id)
);
CREATE TABLE bot_accounts (
    id bigserial,
    station_id bigint,
    kind text,
    token text,
    api_id bigint,
    api_hash text,
    session text,
    is_enabled boolean,
    open boolean,
    PRIMARY KEY (id)
);
CREATE TABLE bot_calls (
    id bigserial,
    station_id bigint,
    account_id bigint,
    place text,
    title text,
    video boolean,
    quality text,
    frames text,
    volume bigint,
    is_enabled boolean,
    asked boolean,
    PRIMARY KEY (id)
);
CREATE TABLE campaigns (
    id bigserial,
    station_id bigint,
    name text,
    sector text,
    start_date text,
    end_date text,
    days jsonb,
    start_time bigint,
    end_time bigint,
    per_day bigint,
    spots jsonb,
    notes text,
    is_enabled boolean,
    created_at timestamp with time zone,
    versions jsonb,
    PRIMARY KEY (id)
);
CREATE TABLE chart_weeks (
    id bigserial,
    station_id bigint,
    made_at timestamp with time zone,
    aired_at timestamp with time zone,
    rows jsonb,
    PRIMARY KEY (id)
);
CREATE TABLE clips (
    id bigserial,
    station_id bigint,
    session_id bigint,
    title text,
    from_sec numeric,
    to_sec numeric,
    shape text,
    status text,
    progress numeric,
    error text,
    size bigint,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE clocks (
    id bigserial,
    station_id bigint,
    name text,
    color text,
    slots jsonb,
    hours jsonb,
    is_enabled boolean,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE computers (
    id bigserial,
    station_id bigint,
    name text,
    upload bigint,
    is_enabled boolean,
    key_hash text,
    key text,
    system text,
    card text,
    codec text,
    seen_at timestamp with time zone,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE custom_fields (
    id bigserial,
    name text,
    short_name text,
    auto_tag text,
    PRIMARY KEY (id)
);
CREATE TABLE dj_chats (
    id bigserial,
    station_id bigint,
    streamer_id bigint,
    chat_id bigint,
    locale text,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE episodes (
    id bigserial,
    podcast_id bigint,
    guid text,
    title text,
    link text,
    description text,
    season bigint,
    number bigint,
    explicit boolean,
    publish_at timestamp with time zone,
    created_at timestamp with time zone,
    chapters jsonb,
    recording_id bigint,
    cuts jsonb,
    media_path text,
    media_name text,
    mime text,
    size bigint,
    length numeric,
    media_id bigint,
    art_at bigint,
    PRIMARY KEY (id)
);
CREATE TABLE extension_notes (
    id bigserial,
    extension_id bigint,
    station_id bigint,
    notes text DEFAULT '',
    PRIMARY KEY (id)
);
CREATE TABLE extension_programs (
    id bigserial,
    code bytea,
    PRIMARY KEY (id)
);
CREATE TABLE extensions (
    id bigserial,
    slug text,
    about jsonb,
    granted jsonb,
    hosts jsonb,
    user_id bigint,
    stations jsonb,
    is_enabled boolean DEFAULT false,
    settings text DEFAULT '',
    created_at timestamp with time zone,
    last_run timestamp with time zone,
    last_error text DEFAULT '',
    PRIMARY KEY (id)
);
CREATE TABLE feeds (
    id bigserial,
    station_id bigint,
    streamer_id bigint,
    key text,
    key_hash text,
    bare boolean,
    PRIMARY KEY (id)
);
CREATE TABLE fetches (
    id bigserial,
    station_id bigint,
    source_id bigint,
    ref text,
    title text,
    artists jsonb,
    album text,
    cover text,
    seconds numeric,
    folder text,
    playlist_id bigint,
    mp3 boolean,
    status text,
    error text,
    media_id bigint,
    created_at timestamp with time zone,
    taken_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE gift_doors (
    id bigserial,
    station_id bigint,
    key_hash text,
    key text,
    kofi text,
    stripe text,
    coffee text,
    PRIMARY KEY (id)
);
CREATE TABLE gifts (
    id bigserial,
    station_id bigint,
    goal_id bigint,
    service text,
    ref text,
    name text,
    text text,
    amount bigint,
    currency text,
    counts bigint,
    shown boolean,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE given_shows (
    id bigserial,
    station_id bigint,
    show_id bigint,
    key text,
    hash text,
    partner text,
    page text,
    listeners bigint,
    on_air boolean,
    seen_at timestamp with time zone,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE goals (
    id bigserial,
    station_id bigint,
    title text,
    target bigint,
    currency text,
    before bigint,
    link text,
    page boolean,
    video text,
    thanks boolean,
    amounts boolean,
    ask boolean,
    is_enabled boolean,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE hls_streams (
    id bigserial,
    station_id bigint,
    name text,
    format text,
    bitrate bigint,
    PRIMARY KEY (id)
);
CREATE TABLE identities (
    id bigserial,
    user_id bigint,
    sign_in_id bigint,
    subject text,
    email text DEFAULT '',
    created_at timestamp with time zone,
    last_used timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE listeners (
    id bigserial,
    station_id bigint,
    mount text,
    kind text,
    ip text,
    hash text,
    user_agent text,
    client text,
    os text,
    device text,
    country text,
    region text,
    city text,
    lat numeric,
    lon numeric,
    started_at timestamp with time zone,
    ended_at timestamp with time zone,
    bytes bigint,
    PRIMARY KEY (id)
);
CREATE TABLE live_sessions (
    id bigserial,
    station_id bigint,
    streamer_id bigint,
    started_at timestamp with time zone,
    ended_at timestamp with time zone,
    recording_path text,
    recording_size bigint,
    edited_path text,
    edited_size bigint,
    edited_length numeric,
    cuts jsonb,
    video_path text,
    video_size bigint,
    voices_path text,
    voices_size bigint,
    client text,
    host text,
    episode_id bigint,
    clean_path text,
    clean_size bigint,
    clean_way text,
    clean_state text,
    clean_error text,
    clean_used boolean,
    clean_first boolean,
    PRIMARY KEY (id)
);
CREATE TABLE live_videos (
    id bigserial,
    station_id bigint,
    name text,
    platform text,
    source text,
    address text,
    key text,
    shape text,
    quality text,
    frames text,
    together text,
    is_enabled boolean,
    channel text,
    app_id text,
    app_secret text,
    codec text,
    PRIMARY KEY (id)
);
CREATE TABLE login_tokens (
    id bigserial,
    user_id bigint,
    hash text,
    expires_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE media (
    id bigserial,
    storage_id bigint,
    unique_id text,
    song_id text,
    path text,
    title text,
    artist text,
    artists jsonb,
    album text,
    genre text,
    lyrics text,
    isrc text,
    year text,
    label text,
    composer text,
    length numeric,
    size bigint,
    mtime bigint,
    uploaded_at timestamp with time zone,
    art_at bigint,
    has_video boolean,
    amplify numeric,
    cue_in numeric,
    cue_out numeric,
    fade_in numeric,
    fade_out numeric,
    start_next numeric,
    vocals numeric,
    loudness numeric,
    true_peak numeric,
    auto_cue_in numeric,
    auto_cue_out numeric,
    analyzed boolean,
    bpm numeric,
    music_key text,
    beats jsonb,
    measured boolean,
    custom jsonb,
    PRIMARY KEY (id)
);
CREATE TABLE media_pairs (
    a_id bigint,
    b_id bigint,
    same boolean,
    apart boolean DEFAULT false NOT NULL,
    lacks numeric,
    more numeric,
    odd numeric,
    PRIMARY KEY (a_id, b_id)
);
CREATE TABLE media_sounds (
    media_id bigserial,
    marks bytea,
    codec text,
    kbps bigint,
    rate bigint,
    channels bigint,
    bits bigint,
    lossless boolean,
    top numeric,
    compared boolean,
    PRIMARY KEY (media_id)
);
CREATE TABLE media_xrays (
    media_id bigint,
    faults jsonb,
    worst bigint,
    as_is boolean DEFAULT false NOT NULL,
    codec text,
    kbps bigint,
    lossless boolean,
    looked_at timestamp with time zone,
    PRIMARY KEY (media_id)
);
CREATE TABLE media_details (
    media_id bigint,
    state text,
    how text,
    sure boolean,
    heard text,
    recording text,
    fields jsonb,
    cover boolean,
    looked_at timestamp with time zone,
    PRIMARY KEY (media_id)
);
CREATE TABLE media_singings (
    media_id bigserial,
    at numeric,
    PRIMARY KEY (media_id)
);
CREATE TABLE media_energies (
    media_id bigint,
    energy numeric NOT NULL,
    PRIMARY KEY (media_id)
);
CREATE TABLE past_credits (
    media_id bigint,
    composer text,
    label text,
    isrc text,
    PRIMARY KEY (media_id)
);
CREATE TABLE rotation_dates (
    id bigserial,
    station_id bigint,
    media_id bigint,
    since timestamp with time zone NOT NULL,
    PRIMARY KEY (id)
);
CREATE TABLE passages (
    id bigserial,
    station_id bigint,
    from_id bigint,
    to_id bigint,
    "out" numeric,
    "in" numeric,
    long numeric,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE jingles (
    id bigserial,
    station_id bigint,
    name text,
    text text,
    voice text,
    speed numeric,
    bed_id bigint,
    bed_from numeric,
    tone text,
    effect text,
    said text,
    media_id bigint,
    PRIMARY KEY (id)
);
CREATE TABLE auditions (
    id bigserial,
    station_id bigint,
    media_id bigint,
    start numeric,
    clip text,
    open boolean,
    choice text,
    yes bigint,
    no bigint,
    created_at timestamp with time zone,
    closed_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE audition_votes (
    audition_id bigint,
    ip_hash text,
    likes boolean,
    created_at timestamp with time zone,
    PRIMARY KEY (audition_id, ip_hash)
);
CREATE TABLE board_items (
    id bigserial,
    station_id bigint,
    kind text,
    text text,
    day text,
    user_id bigint,
    streamer_id bigint,
    media_id bigint,
    episode_id bigint,
    by_id bigint,
    by_name text,
    done_at timestamp with time zone,
    done_by text,
    reminded text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE event_goings (
    event_id bigint NOT NULL,
    key_hash text NOT NULL,
    created_at timestamp with time zone,
    PRIMARY KEY (event_id, key_hash)
);
CREATE TABLE events (
    id bigserial,
    station_id bigint NOT NULL,
    title text,
    text text,
    starts_at timestamp with time zone NOT NULL,
    ends_at timestamp with time zone NOT NULL,
    place text,
    address text,
    tickets text,
    on_air boolean,
    streamer_id bigint,
    counted boolean,
    remind bigint,
    canceled boolean,
    is_enabled boolean,
    art_at bigint,
    created_at timestamp with time zone,
    reminded_at timestamp with time zone,
    went bigint,
    PRIMARY KEY (id)
);
CREATE TABLE guest_consents (
    id bigserial,
    station_id bigint,
    created_at timestamp with time zone,
    answered_at timestamp with time zone,
    name text,
    way text,
    lang text,
    text text,
    asked jsonb,
    agreed jsonb,
    withdrawn jsonb,
    sessions jsonb,
    code text,
    PRIMARY KEY (id)
);
CREATE TABLE heart_lists (
    id bigserial,
    station_id bigint,
    key_hash text,
    created_at timestamp with time zone,
    opened_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE hearts (
    list_id bigint NOT NULL,
    song_id text NOT NULL,
    station_id bigint,
    title text NOT NULL,
    artist text NOT NULL,
    created_at timestamp with time zone NOT NULL,
    PRIMARY KEY (list_id, song_id)
);
CREATE TABLE practices (
    id bigserial,
    station_id bigint,
    user_id bigint,
    name text,
    state text,
    length numeric,
    tracks jsonb,
    report jsonb,
    note text,
    note_by text,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE room_messages (
    id bigserial,
    station_id bigint NOT NULL,
    person_id bigint,
    nick text,
    text text,
    shown_at timestamp with time zone,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE room_people (
    id bigserial,
    station_id bigint NOT NULL,
    plain text NOT NULL,
    nick text NOT NULL,
    key_hash text NOT NULL,
    net text,
    muted_until timestamp with time zone,
    banned_until timestamp with time zone,
    seen_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE sponsor_asks (
    id bigserial,
    campaign_id bigint,
    station_id bigint,
    state text,
    name text,
    length numeric,
    instead boolean,
    plan jsonb,
    note text,
    answer text,
    answered_at timestamp with time zone,
    answered_by text,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE sponsor_doors (
    id bigserial,
    campaign_id bigint,
    station_id bigint,
    mail text,
    locale text,
    key text,
    hash text,
    seen_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE month_pages (
    id bigserial,
    station_id bigint,
    campaign_id bigint,
    month text,
    data jsonb,
    made_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE month_posts (
    id bigserial,
    station_id bigint,
    enabled boolean,
    mails jsonb,
    telegram boolean,
    locale text,
    key text,
    hash text,
    last text,
    PRIMARY KEY (id)
);
CREATE TABLE month_sents (
    id bigserial,
    station_id bigint,
    month text,
    campaign_id bigint,
    dest text,
    sent_at timestamp with time zone,
    tries bigint,
    tried_at timestamp with time zone,
    error text,
    PRIMARY KEY (id)
);
CREATE TABLE month_sponsors (
    id bigserial,
    campaign_id bigint,
    station_id bigint,
    mail text,
    key text,
    hash text,
    PRIMARY KEY (id)
);
CREATE TABLE mounts (
    id bigserial,
    station_id bigint,
    name text,
    display_name text,
    is_default boolean,
    is_visible boolean,
    format text,
    bitrate bigint,
    relay_url text,
    custom_url text,
    intro_path text,
    max_listener_hours bigint,
    sound text,
    ear jsonb,
    PRIMARY KEY (id)
);
CREATE TABLE music_sources (
    id bigserial,
    kind text,
    name text,
    address text,
    username text,
    password text,
    is_enabled boolean,
    away boolean DEFAULT false NOT NULL,
    PRIMARY KEY (id)
);
CREATE TABLE pads (
    id bigserial,
    station_id bigint,
    media_id bigint,
    label text,
    color text,
    mode text,
    volume numeric,
    duck boolean,
    midi bigint,
    "position" bigint,
    PRIMARY KEY (id)
);
CREATE TABLE passkeys (
    id bigserial,
    user_id bigint,
    name text,
    cred_id bytea,
    data bytea,
    created_at timestamp with time zone,
    last_used timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE phone_lines (
    id bigserial,
    station_id bigint,
    is_enabled boolean,
    number text,
    server text,
    transport text,
    username text,
    login text,
    password text,
    blocked jsonb,
    refuse_anon boolean DEFAULT false NOT NULL,
    PRIMARY KEY (id)
);
CREATE TABLE playlist_folders (
    id bigserial,
    playlist_id bigint,
    path text,
    PRIMARY KEY (id)
);
CREATE TABLE playlist_media (
    id bigserial,
    playlist_id bigint,
    media_id bigint,
    "position" bigint,
    shuffle_pos bigint,
    pending boolean,
    from_folder boolean,
    from_rules boolean,
    PRIMARY KEY (id)
);
CREATE TABLE playlists (
    id bigserial,
    station_id bigint,
    name text,
    description text,
    color text,
    is_enabled boolean,
    type text,
    source text,
    play_order text,
    weight bigint,
    per_songs bigint,
    per_minutes bigint,
    per_hour_minute bigint,
    is_jingle boolean,
    avoid_duplicates boolean,
    interrupt boolean,
    in_requests boolean,
    in_on_demand boolean,
    remote_url text,
    remote_type text,
    remote_buffer numeric,
    members jsonb,
    mix boolean,
    smart jsonb,
    queue_reset_at timestamp with time zone,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE podcasts (
    id bigserial,
    station_id bigint,
    storage_id bigint,
    guid text,
    title text,
    link text,
    description text,
    language text,
    author text,
    email text,
    categories jsonb,
    explicit boolean,
    is_enabled boolean,
    source text,
    playlist_id bigint,
    auto_publish boolean,
    allow_download boolean,
    art_at bigint,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE push_subs (
    id bigserial,
    station_id bigint,
    endpoint text,
    key text,
    auth text,
    shows jsonb,
    events jsonb,
    locale text,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE queue_items (
    id bigserial,
    station_id bigint,
    "position" bigint,
    media_id bigint,
    playlist_id bigint,
    request_id bigint,
    campaign_id bigint,
    announce_id bigint,
    message_id bigint,
    host boolean,
    says jsonb,
    uri text,
    song_id text,
    title text,
    artist text,
    album text,
    duration numeric,
    manual boolean,
    is_jingle boolean,
    sent boolean,
    play_at timestamp with time zone,
    created_at timestamp with time zone,
    log jsonb,
    block text,
    sent_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE quiz_answers (
    id bigserial,
    quiz_id bigint,
    who text,
    name text,
    contact text,
    text text,
    "right" boolean,
    place text,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE quizzes (
    id bigserial,
    station_id bigint,
    question text,
    choices jsonb,
    answers jsonb,
    prize text,
    mode text,
    minutes bigint,
    contact boolean,
    chat boolean,
    video boolean,
    status text,
    opened_at timestamp with time zone,
    closes_at timestamp with time zone,
    closed_at timestamp with time zone,
    winner_id bigint,
    passed jsonb,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE relays (
    id bigserial,
    station_id bigint,
    display_name text,
    type text,
    url text,
    mount text,
    admin_user text,
    admin_password text,
    is_visible boolean,
    enable_autodj boolean,
    source_host text,
    source_port bigint,
    source_mount text,
    source_user text,
    source_password text,
    format text,
    bitrate bigint,
    is_public boolean,
    PRIMARY KEY (id)
);
CREATE TABLE role_permissions (
    id bigserial,
    role_id bigint,
    station_id bigint,
    actions jsonb,
    PRIMARY KEY (id)
);
CREATE TABLE roles (
    id bigserial,
    name text NOT NULL,
    is_super boolean,
    global jsonb,
    PRIMARY KEY (id)
);
CREATE TABLE rundowns (
    id bigserial,
    station_id bigint,
    name text,
    show_id bigint,
    starts_at timestamp with time zone,
    items jsonb,
    key text,
    started_at timestamp with time zone,
    item bigint,
    since timestamp with time zone,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE schedule_items (
    id bigserial,
    playlist_id bigint,
    streamer_id bigint,
    start_time bigint,
    end_time bigint,
    start_date text,
    end_date text,
    days jsonb,
    loop_once boolean,
    event_id bigint,
    PRIMARY KEY (id)
);
CREATE TABLE sessions (
    id text NOT NULL,
    user_id bigint,
    two_fa_ok boolean,
    ip text,
    user_agent text,
    created_at timestamp with time zone,
    last_seen timestamp with time zone,
    expires_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE setting_rows (
    key text NOT NULL,
    value jsonb,
    PRIMARY KEY (key)
);
CREATE TABLE sftp_users (
    id bigserial,
    station_id bigint,
    username text,
    password_hash text,
    public_keys text,
    PRIMARY KEY (id)
);
CREATE TABLE shifts (
    id bigserial,
    station_id bigint,
    streamer_id bigint,
    start timestamp with time zone,
    until timestamp with time zone,
    note text,
    taken_by bigint,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE shows (
    id bigserial,
    station_id bigint,
    name text,
    text text,
    hosts jsonb,
    playlists jsonb,
    streamers jsonb,
    podcast_id bigint,
    auto_publish boolean,
    alerts boolean,
    is_enabled boolean,
    art_at bigint,
    created_at timestamp with time zone,
    alerted_at timestamp with time zone,
    announce bigint,
    announced_for timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE sign_ins (
    id bigserial,
    name text,
    issuer text,
    client_id text,
    secret text DEFAULT '',
    role_id bigint DEFAULT 0,
    domain text DEFAULT '',
    trusts_email boolean DEFAULT false,
    is_enabled boolean DEFAULT false,
    PRIMARY KEY (id)
);
CREATE TABLE song_histories (
    id bigserial,
    station_id bigint,
    started_at timestamp with time zone,
    ended_at timestamp with time zone,
    song_id text,
    media_id bigint,
    playlist_id bigint,
    streamer_id bigint,
    request_id bigint,
    campaign_id bigint,
    announce_id bigint,
    host boolean,
    relayed text,
    title text,
    artist text,
    album text,
    duration numeric,
    listeners_start bigint,
    listeners_end bigint,
    unique_listeners bigint,
    delta bigint,
    visible boolean,
    listen_seconds numeric,
    away boolean,
    areas jsonb,
    PRIMARY KEY (id)
);
CREATE TABLE song_requests (
    id bigserial,
    station_id bigint,
    media_id bigint,
    ip_hash text,
    name text,
    message text,
    approved boolean,
    accepted boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone,
    played_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE song_votes (
    id bigserial,
    station_id bigint,
    song_id text,
    ip_hash text,
    value bigint,
    title text,
    artist text,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE stations (
    id bigserial,
    uuid uuid DEFAULT gen_random_uuid(),
    name text NOT NULL,
    short_name text NOT NULL,
    description text,
    genre text,
    url text,
    timezone text DEFAULT 'Europe/Rome'::text,
    is_enabled boolean,
    created_at timestamp with time zone,
    enable_public_page boolean,
    enable_requests boolean,
    request_delay bigint,
    request_threshold bigint,
    enable_streamers boolean,
    disconnect_ban bigint,
    enable_on_demand boolean,
    enable_on_demand_download boolean,
    back_minutes bigint,
    enable_hls boolean,
    enable_votes boolean,
    enable_hearts boolean,
    dedications boolean,
    hide_days boolean,
    enable_messages boolean,
    enable_voice_messages boolean,
    transcribe_messages boolean,
    history_items bigint,
    max_listeners bigint,
    broadcast jsonb,
    branding jsonb,
    access jsonb,
    recommend jsonb,
    video jsonb,
    next_vote jsonb,
    host jsonb,
    chart jsonb,
    pronunciations jsonb,
    limits jsonb,
    domain text DEFAULT '',
    media_storage_id bigint,
    recordings_storage_id bigint,
    podcasts_storage_id bigint,
    fallback_path text,
    api_secret text,
    harbor_pass text,
    local_ads boolean DEFAULT false,
    alexa jsonb,
    audition jsonb,
    rotation jsonb,
    energy jsonb,
    room jsonb,
    words jsonb,
    consent jsonb,
    PRIMARY KEY (id)
);
CREATE TABLE storage_locations (
    id bigserial,
    type text,
    name text,
    adapter text DEFAULT 'local'::text,
    path text,
    quota_bytes bigint,
    used_bytes bigint,
    s3_endpoint text,
    s3_region text,
    s3_bucket text,
    s3_access_key text,
    s3_secret_key text,
    s3_path_style boolean,
    sftp_host text,
    sftp_port bigint,
    sftp_user text,
    sftp_password text,
    sftp_key text,
    sftp_host_key text,
    move_to bigint,
    mirror_id bigint,
    mirror_at timestamp with time zone,
    mirror_error text,
    doubles text,
    xray text,
    details text,
    acoust_id text,
    singing text,
    PRIMARY KEY (id)
);
CREATE TABLE streamers (
    id bigserial,
    station_id bigint,
    username text,
    password_hash text,
    display_name text,
    comments text,
    is_active boolean,
    enforce_schedule boolean,
    blocked_until timestamp with time zone,
    art_at bigint,
    remind_minutes bigint DEFAULT 60 NOT NULL,
    reminded_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE studio_messages (
    id bigserial,
    station_id bigint,
    name text,
    text text,
    is_read boolean,
    ip_hash text,
    created_at timestamp with time zone,
    length numeric,
    writing boolean,
    aired_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE taken_shows (
    id bigserial,
    station_id bigint,
    link text,
    name text,
    text text,
    "from" text,
    page text,
    stream text,
    times jsonb,
    is_enabled boolean,
    error text,
    checked_at timestamp with time zone,
    aired_at timestamp with time zone,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE telegram_chats (
    id bigserial,
    chat_id bigint,
    user_id bigint,
    station_id bigint,
    name text,
    locale text,
    alerts boolean,
    menu bigint DEFAULT 0 NOT NULL,
    menu_at bigint DEFAULT 0 NOT NULL,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE track_lyrics (
    media_id bigserial,
    song_id text,
    text text,
    checked_at timestamp with time zone,
    PRIMARY KEY (media_id)
);
CREATE TABLE station_apps (
    id bigserial,
    station_id bigint,
    is_enabled boolean,
    name text,
    package text,
    color text,
    play_url text,
    apple_url text,
    version bigint,
    code bigint,
    made text,
    private_key text,
    certificate text,
    PRIMARY KEY (id)
);
CREATE TABLE tv_airings (
    id bigserial,
    station_id bigint,
    video_id bigint,
    list_id bigint,
    title text,
    kind text,
    starts_at timestamp with time zone,
    seconds numeric,
    first bigint,
    pieces bigint,
    seq bigint,
    breaks bigint,
    plan jsonb,
    PRIMARY KEY (id)
);
CREATE TABLE tv_channels (
    id bigserial,
    station_id bigint,
    is_enabled boolean,
    quality bigint,
    frames bigint,
    jingle_every bigint,
    ad_every bigint,
    ads_in_a_row bigint,
    break_long boolean,
    on_page boolean,
    PRIMARY KEY (id)
);
CREATE TABLE tv_lists (
    id bigserial,
    station_id bigint,
    name text,
    is_enabled boolean,
    how text,
    on_time boolean,
    videos jsonb,
    schedule jsonb,
    PRIMARY KEY (id)
);
CREATE TABLE tv_videos (
    id bigserial,
    station_id bigint,
    title text,
    kind text,
    start_date text,
    end_date text,
    status text,
    progress numeric,
    error text,
    key text,
    source text,
    length numeric,
    quality bigint,
    frames bigint,
    size bigint,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE unprocessable_media (
    id bigserial,
    storage_id bigint,
    path text,
    mtime bigint,
    error text,
    created_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE user_roles (
    user_id bigint NOT NULL,
    role_id bigint NOT NULL,
    PRIMARY KEY (user_id, role_id)
);
CREATE TABLE users (
    id bigserial,
    email text NOT NULL,
    name text,
    password_hash text,
    locale text,
    theme text DEFAULT 'system'::text,
    totp_secret text,
    recovery_codes jsonb,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    PRIMARY KEY (id)
);
CREATE TABLE viewer_samples (
    id bigserial,
    station_id bigint,
    kind text,
    ref_id bigint,
    moment timestamp with time zone,
    platform text,
    name text,
    max bigint,
    avg numeric,
    samples bigint,
    PRIMARY KEY (id)
);
CREATE TABLE vitals (
    moment timestamp with time zone NOT NULL,
    samples bigint,
    cpu numeric,
    cpu_max numeric,
    stolen numeric,
    memory numeric,
    late bigint,
    holes bigint,
    silent numeric,
    dropped bigint,
    PRIMARY KEY (moment)
);
CREATE TABLE webhooks (
    id bigserial,
    station_id bigint,
    name text,
    type text,
    is_enabled boolean,
    triggers jsonb,
    config jsonb,
    last_sent timestamp with time zone,
    last_error text,
    PRIMARY KEY (id)
);
CREATE INDEX idx_audit_logs_change ON audit_logs (change);
CREATE INDEX idx_media_pairs_b_id ON media_pairs (b_id);
CREATE INDEX idx_media_xrays_worst ON media_xrays (worst);
CREATE INDEX idx_media_details_state ON media_details (state);
CREATE UNIQUE INDEX idx_rotation_date ON rotation_dates (station_id, media_id);
CREATE INDEX idx_rotation_dates_media_id ON rotation_dates (media_id);
CREATE UNIQUE INDEX idx_passage ON passages (station_id, from_id, to_id);
CREATE INDEX idx_passages_from_id ON passages (from_id);
CREATE INDEX idx_passages_to_id ON passages (to_id);
CREATE INDEX idx_jingles_station_id ON jingles (station_id);
CREATE INDEX idx_jingles_media_id ON jingles (media_id);
CREATE INDEX idx_auditions_station_id ON auditions (station_id);
CREATE INDEX idx_auditions_media_id ON auditions (media_id);
CREATE INDEX idx_episodes_recording_id ON episodes (recording_id);
CREATE INDEX idx_schedule_items_event_id ON schedule_items (event_id);
CREATE INDEX idx_board_items_episode_id ON board_items (episode_id);
CREATE INDEX idx_board_items_media_id ON board_items (media_id);
CREATE INDEX idx_board_items_station_id ON board_items (station_id);
CREATE INDEX idx_board_items_streamer_id ON board_items (streamer_id);
CREATE INDEX idx_board_items_user_id ON board_items (user_id);
CREATE INDEX idx_events_station_id ON events (station_id);
CREATE INDEX idx_guest_consents_code ON guest_consents (code);
CREATE INDEX idx_guest_consents_station_id ON guest_consents (station_id);
CREATE INDEX idx_heart ON hearts (station_id, song_id);
CREATE UNIQUE INDEX idx_heart_lists_key_hash ON heart_lists (key_hash);
CREATE INDEX idx_heart_lists_opened_at ON heart_lists (opened_at);
CREATE INDEX idx_heart_lists_station_id ON heart_lists (station_id);
CREATE INDEX idx_practices_created_at ON practices (created_at);
CREATE INDEX idx_practices_state ON practices (state);
CREATE INDEX idx_practices_station_id ON practices (station_id);
CREATE INDEX idx_practices_user_id ON practices (user_id);
CREATE INDEX idx_room_messages_person_id ON room_messages (person_id);
CREATE INDEX idx_room_messages_station_id ON room_messages (station_id);
CREATE UNIQUE INDEX idx_room_people_key_hash ON room_people (key_hash);
CREATE INDEX idx_room_people_seen_at ON room_people (seen_at);
CREATE INDEX idx_sponsor_asks_campaign_id ON sponsor_asks (campaign_id);
CREATE INDEX idx_sponsor_asks_station_id ON sponsor_asks (station_id);
CREATE UNIQUE INDEX idx_sponsor_doors_campaign_id ON sponsor_doors (campaign_id);
CREATE INDEX idx_sponsor_doors_hash ON sponsor_doors (hash);
CREATE INDEX idx_sponsor_doors_station_id ON sponsor_doors (station_id);
CREATE UNIQUE INDEX room_name ON room_people (station_id, plain);
CREATE UNIQUE INDEX idx_month_page ON month_pages (station_id, campaign_id, month);
CREATE INDEX idx_month_posts_hash ON month_posts (hash);
CREATE UNIQUE INDEX idx_month_posts_station_id ON month_posts (station_id);
CREATE UNIQUE INDEX idx_month_sent ON month_sents (station_id, month, campaign_id, dest);
CREATE UNIQUE INDEX idx_month_sponsors_campaign_id ON month_sponsors (campaign_id);
CREATE INDEX idx_month_sponsors_hash ON month_sponsors (hash);
CREATE INDEX idx_month_sponsors_station_id ON month_sponsors (station_id);
CREATE INDEX idx_alarms_endpoint ON alarms (endpoint);
CREATE INDEX idx_alarms_station_id ON alarms (station_id);
CREATE UNIQUE INDEX idx_an ON analytics (station_id, period, moment);
CREATE INDEX idx_announcements_station_id ON announcements (station_id);
CREATE INDEX idx_api_keys_user_id ON api_keys (user_id);
CREATE INDEX idx_audit_logs_created_at ON audit_logs (created_at);
CREATE INDEX idx_audit_logs_station_id ON audit_logs (station_id);
CREATE INDEX idx_automations_station_id ON automations (station_id);
CREATE INDEX idx_bot_accounts_station_id ON bot_accounts (station_id);
CREATE INDEX idx_bot_calls_account_id ON bot_calls (account_id);
CREATE INDEX idx_bot_calls_station_id ON bot_calls (station_id);
CREATE INDEX idx_campaigns_station_id ON campaigns (station_id);
CREATE INDEX idx_chart_weeks_station_id ON chart_weeks (station_id);
CREATE INDEX idx_clips_session_id ON clips (session_id);
CREATE INDEX idx_clips_station_id ON clips (station_id);
CREATE INDEX idx_clocks_station_id ON clocks (station_id);
CREATE UNIQUE INDEX idx_computers_key_hash ON computers (key_hash);
CREATE INDEX idx_computers_station_id ON computers (station_id);
CREATE UNIQUE INDEX idx_custom_fields_short_name ON custom_fields (short_name);
CREATE INDEX idx_dj_chats_chat_id ON dj_chats (chat_id);
CREATE INDEX idx_dj_chats_station_id ON dj_chats (station_id);
CREATE INDEX idx_dj_chats_streamer_id ON dj_chats (streamer_id);
CREATE INDEX idx_episodes_media_id ON episodes (media_id);
CREATE INDEX idx_episodes_podcast_id ON episodes (podcast_id);
CREATE UNIQUE INDEX idx_feeds_key_hash ON feeds (key_hash);
CREATE INDEX idx_feeds_station_id ON feeds (station_id);
CREATE UNIQUE INDEX idx_feeds_streamer_id ON feeds (streamer_id);
CREATE INDEX idx_fetches_station_id ON fetches (station_id);
CREATE INDEX idx_fetches_status ON fetches (status);
CREATE UNIQUE INDEX idx_gift_doors_key_hash ON gift_doors (key_hash);
CREATE UNIQUE INDEX idx_gift_doors_station_id ON gift_doors (station_id);
CREATE UNIQUE INDEX idx_gift_ref ON gifts (station_id, service, ref);
CREATE INDEX idx_gifts_goal_id ON gifts (goal_id);
CREATE INDEX idx_gifts_station_id ON gifts (station_id);
CREATE UNIQUE INDEX idx_given_shows_hash ON given_shows (hash);
CREATE INDEX idx_given_shows_show_id ON given_shows (show_id);
CREATE INDEX idx_given_shows_station_id ON given_shows (station_id);
CREATE INDEX idx_goals_station_id ON goals (station_id);
CREATE UNIQUE INDEX idx_identities_sign_in_id ON identities (sign_in_id, subject);
CREATE INDEX idx_identities_user_id ON identities (user_id);
CREATE UNIQUE INDEX idx_extension_notes ON extension_notes (extension_id, station_id);
CREATE UNIQUE INDEX idx_extensions_slug ON extensions (slug);
CREATE INDEX idx_hist ON song_histories (station_id, started_at);
CREATE INDEX idx_hist_open ON song_histories (station_id) WHERE (ended_at IS NULL);
CREATE INDEX idx_hist_todo ON song_histories (id) WHERE (listen_seconds IS NULL);
CREATE INDEX idx_hls_streams_station_id ON hls_streams (station_id);
CREATE INDEX idx_listeners_ended_at ON listeners (ended_at);
CREATE INDEX idx_listeners_hash ON listeners (hash);
CREATE INDEX idx_listeners_open ON listeners (station_id) WHERE (ended_at IS NULL);
CREATE INDEX idx_listeners_span ON listeners USING gist (tstzrange(started_at,
CASE
    WHEN (ended_at > started_at) THEN ended_at
    WHEN (ended_at IS NOT NULL) THEN started_at
    ELSE NULL::timestamp with time zone
END));
CREATE INDEX idx_live_sessions_station_id ON live_sessions (station_id);
CREATE INDEX idx_live_sessions_streamer_id ON live_sessions (streamer_id);
CREATE INDEX idx_live_videos_station_id ON live_videos (station_id);
CREATE UNIQUE INDEX idx_login_tokens_hash ON login_tokens (hash);
CREATE INDEX idx_login_tokens_user_id ON login_tokens (user_id);
CREATE INDEX idx_lst ON listeners (station_id, started_at);
CREATE UNIQUE INDEX idx_media_path ON media (storage_id, path);
CREATE INDEX idx_media_song_id ON media (song_id);
CREATE UNIQUE INDEX idx_media_unique_id ON media (unique_id);
CREATE INDEX idx_mounts_station_id ON mounts (station_id);
CREATE INDEX idx_pads_media_id ON pads (media_id);
CREATE INDEX idx_pads_station_id ON pads (station_id);
CREATE UNIQUE INDEX idx_passkeys_cred_id ON passkeys (cred_id);
CREATE INDEX idx_passkeys_user_id ON passkeys (user_id);
CREATE UNIQUE INDEX idx_phone_lines_station_id ON phone_lines (station_id);
CREATE UNIQUE INDEX idx_pl_media ON playlist_media (playlist_id, media_id);
CREATE INDEX idx_playlist_folders_playlist_id ON playlist_folders (playlist_id);
CREATE INDEX idx_playlist_media_media_id ON playlist_media (media_id);
CREATE INDEX idx_playlists_station_id ON playlists (station_id);
CREATE INDEX idx_podcasts_station_id ON podcasts (station_id);
CREATE UNIQUE INDEX idx_push ON push_subs (station_id, endpoint);
CREATE INDEX idx_queue_items_campaign_id ON queue_items (campaign_id);
CREATE INDEX idx_queue_items_media_id ON queue_items (media_id);
CREATE INDEX idx_queue_items_playlist_id ON queue_items (playlist_id);
CREATE INDEX idx_queue_items_station_id ON queue_items (station_id);
CREATE UNIQUE INDEX idx_quiz_who ON quiz_answers (quiz_id, who);
CREATE INDEX idx_quizzes_station_id ON quizzes (station_id);
CREATE INDEX idx_quizzes_status ON quizzes (status);
CREATE INDEX idx_relays_station_id ON relays (station_id);
CREATE INDEX idx_requests_open ON song_requests (station_id) WHERE (played_at IS NULL);
CREATE INDEX idx_role_permissions_role_id ON role_permissions (role_id);
CREATE INDEX idx_role_permissions_station_id ON role_permissions (station_id);
CREATE INDEX idx_rundowns_key ON rundowns (key);
CREATE INDEX idx_rundowns_station_id ON rundowns (station_id);
CREATE INDEX idx_schedule_items_playlist_id ON schedule_items (playlist_id);
CREATE INDEX idx_schedule_items_streamer_id ON schedule_items (streamer_id);
CREATE INDEX idx_sessions_expires_at ON sessions (expires_at);
CREATE INDEX idx_sessions_user_id ON sessions (user_id);
CREATE INDEX idx_sftp_users_station_id ON sftp_users (station_id);
CREATE UNIQUE INDEX idx_sftp_users_username ON sftp_users (username);
CREATE INDEX idx_shifts_start ON shifts (start);
CREATE INDEX idx_shifts_station_id ON shifts (station_id);
CREATE INDEX idx_shifts_streamer_id ON shifts (streamer_id);
CREATE INDEX idx_shifts_taken_by ON shifts (taken_by);
CREATE INDEX idx_shows_station_id ON shows (station_id);
CREATE INDEX idx_song_histories_campaign_id ON song_histories (campaign_id);
CREATE INDEX idx_song_histories_media_id ON song_histories (media_id);
CREATE INDEX idx_song_histories_playlist_id ON song_histories (playlist_id);
CREATE INDEX idx_song_histories_song_id ON song_histories (song_id);
CREATE INDEX idx_song_requests_ip_hash ON song_requests (ip_hash);
CREATE INDEX idx_song_requests_media_id ON song_requests (media_id);
CREATE INDEX idx_song_requests_station_id ON song_requests (station_id);
CREATE UNIQUE INDEX idx_stations_short_name ON stations (short_name);
CREATE UNIQUE INDEX idx_stations_uuid ON stations (uuid);
CREATE INDEX idx_storage_locations_type ON storage_locations (type);
CREATE UNIQUE INDEX idx_streamer ON streamers (station_id, username);
CREATE INDEX idx_studio_messages_created_at ON studio_messages (created_at);
CREATE INDEX idx_studio_messages_station_id ON studio_messages (station_id);
CREATE INDEX idx_taken_shows_station_id ON taken_shows (station_id);
CREATE UNIQUE INDEX idx_telegram_chats_chat_id ON telegram_chats (chat_id);
CREATE INDEX idx_telegram_chats_user_id ON telegram_chats (user_id);
CREATE INDEX idx_tv_airings_seq ON tv_airings (station_id, seq);
CREATE INDEX idx_tv_airings_video_id ON tv_airings (video_id);
CREATE UNIQUE INDEX idx_tv_channels_station_id ON tv_channels (station_id);
CREATE INDEX idx_tv_lists_station_id ON tv_lists (station_id);
CREATE INDEX idx_tv_videos_station_id ON tv_videos (station_id);
CREATE UNIQUE INDEX idx_unproc ON unprocessable_media (storage_id, path);
CREATE UNIQUE INDEX idx_users_email ON users (email);
CREATE UNIQUE INDEX idx_viewers ON viewer_samples (station_id, kind, ref_id, moment);
CREATE UNIQUE INDEX idx_vote ON song_votes (station_id, song_id, ip_hash);
CREATE INDEX idx_webhooks_station_id ON webhooks (station_id);
ALTER TABLE media_pairs ADD CONSTRAINT fk_media_pairs_a FOREIGN KEY (a_id) REFERENCES media(id) ON DELETE CASCADE;
ALTER TABLE media_pairs ADD CONSTRAINT fk_media_pairs_b FOREIGN KEY (b_id) REFERENCES media(id) ON DELETE CASCADE;
ALTER TABLE media_sounds ADD CONSTRAINT fk_media_sounds_media FOREIGN KEY (media_id) REFERENCES media(id) ON DELETE CASCADE;
ALTER TABLE media_xrays ADD CONSTRAINT fk_media_xrays_media FOREIGN KEY (media_id) REFERENCES media(id) ON DELETE CASCADE;
ALTER TABLE media_details ADD CONSTRAINT fk_media_details_media FOREIGN KEY (media_id) REFERENCES media(id) ON DELETE CASCADE;
ALTER TABLE media_singings ADD CONSTRAINT fk_media_singings_media FOREIGN KEY (media_id) REFERENCES media(id) ON DELETE CASCADE;
ALTER TABLE media_energies ADD CONSTRAINT fk_media_energies_media FOREIGN KEY (media_id) REFERENCES media(id) ON DELETE CASCADE;
ALTER TABLE rotation_dates ADD CONSTRAINT fk_rotation_dates_media FOREIGN KEY (media_id) REFERENCES media(id) ON DELETE CASCADE;
ALTER TABLE passages ADD CONSTRAINT fk_passages_from FOREIGN KEY (from_id) REFERENCES media(id) ON DELETE CASCADE;
ALTER TABLE passages ADD CONSTRAINT fk_passages_to FOREIGN KEY (to_id) REFERENCES media(id) ON DELETE CASCADE;
ALTER TABLE jingles ADD CONSTRAINT fk_jingles_media FOREIGN KEY (media_id) REFERENCES media(id) ON DELETE SET NULL;
ALTER TABLE auditions ADD CONSTRAINT fk_auditions_media FOREIGN KEY (media_id) REFERENCES media(id) ON DELETE CASCADE;
ALTER TABLE audition_votes ADD CONSTRAINT fk_audition_votes_audition FOREIGN KEY (audition_id) REFERENCES auditions(id) ON DELETE CASCADE;
ALTER TABLE board_items ADD CONSTRAINT fk_board_items_episode FOREIGN KEY (episode_id) REFERENCES episodes(id) ON DELETE CASCADE;
ALTER TABLE board_items ADD CONSTRAINT fk_board_items_media FOREIGN KEY (media_id) REFERENCES media(id) ON DELETE CASCADE;
ALTER TABLE board_items ADD CONSTRAINT fk_board_items_streamer FOREIGN KEY (streamer_id) REFERENCES streamers(id) ON DELETE SET NULL;
ALTER TABLE board_items ADD CONSTRAINT fk_board_items_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE event_goings ADD CONSTRAINT fk_event_goings_event FOREIGN KEY (event_id) REFERENCES events(id) ON DELETE CASCADE;
ALTER TABLE hearts ADD CONSTRAINT fk_hearts_list FOREIGN KEY (list_id) REFERENCES heart_lists(id) ON DELETE CASCADE;
ALTER TABLE room_messages ADD CONSTRAINT fk_room_messages_person FOREIGN KEY (person_id) REFERENCES room_people(id) ON DELETE CASCADE;
ALTER TABLE room_messages ADD CONSTRAINT fk_room_messages_station FOREIGN KEY (station_id) REFERENCES stations(id) ON DELETE CASCADE;
ALTER TABLE room_people ADD CONSTRAINT fk_room_people_station FOREIGN KEY (station_id) REFERENCES stations(id) ON DELETE CASCADE;
ALTER TABLE sponsor_asks ADD CONSTRAINT fk_sponsor_asks_campaign FOREIGN KEY (campaign_id) REFERENCES campaigns(id) ON DELETE CASCADE;
ALTER TABLE sponsor_doors ADD CONSTRAINT fk_sponsor_doors_campaign FOREIGN KEY (campaign_id) REFERENCES campaigns(id) ON DELETE CASCADE;
ALTER TABLE month_sponsors ADD CONSTRAINT fk_month_sponsors_campaign FOREIGN KEY (campaign_id) REFERENCES campaigns(id) ON DELETE CASCADE;
ALTER TABLE api_keys ADD CONSTRAINT fk_api_keys_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE episodes ADD CONSTRAINT fk_episodes_podcast FOREIGN KEY (podcast_id) REFERENCES podcasts(id) ON DELETE CASCADE;
ALTER TABLE given_shows ADD CONSTRAINT fk_given_shows_show FOREIGN KEY (show_id) REFERENCES shows(id) ON DELETE CASCADE;
ALTER TABLE live_sessions ADD CONSTRAINT fk_live_sessions_streamer FOREIGN KEY (streamer_id) REFERENCES streamers(id) ON DELETE CASCADE;
ALTER TABLE pads ADD CONSTRAINT fk_pads_media FOREIGN KEY (media_id) REFERENCES media(id) ON DELETE CASCADE;
ALTER TABLE playlist_folders ADD CONSTRAINT fk_playlists_folders FOREIGN KEY (playlist_id) REFERENCES playlists(id) ON DELETE CASCADE;
ALTER TABLE playlist_media ADD CONSTRAINT fk_playlist_media_media FOREIGN KEY (media_id) REFERENCES media(id) ON DELETE CASCADE;
ALTER TABLE playlist_media ADD CONSTRAINT fk_playlist_media_playlist FOREIGN KEY (playlist_id) REFERENCES playlists(id) ON DELETE CASCADE;
ALTER TABLE queue_items ADD CONSTRAINT fk_queue_items_media FOREIGN KEY (media_id) REFERENCES media(id) ON DELETE CASCADE;
ALTER TABLE queue_items ADD CONSTRAINT fk_queue_items_playlist FOREIGN KEY (playlist_id) REFERENCES playlists(id) ON DELETE CASCADE;
ALTER TABLE quiz_answers ADD CONSTRAINT fk_quiz_answers_quiz FOREIGN KEY (quiz_id) REFERENCES quizzes(id) ON DELETE CASCADE;
ALTER TABLE role_permissions ADD CONSTRAINT fk_roles_permissions FOREIGN KEY (role_id) REFERENCES roles(id) ON DELETE CASCADE;
ALTER TABLE schedule_items ADD CONSTRAINT fk_playlists_schedule FOREIGN KEY (playlist_id) REFERENCES playlists(id) ON DELETE CASCADE;
ALTER TABLE schedule_items ADD CONSTRAINT fk_streamers_schedule FOREIGN KEY (streamer_id) REFERENCES streamers(id) ON DELETE CASCADE;
ALTER TABLE song_requests ADD CONSTRAINT fk_song_requests_media FOREIGN KEY (media_id) REFERENCES media(id) ON DELETE CASCADE;
ALTER TABLE user_roles ADD CONSTRAINT fk_user_roles_role FOREIGN KEY (role_id) REFERENCES roles(id) ON DELETE CASCADE;
ALTER TABLE user_roles ADD CONSTRAINT fk_user_roles_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;
