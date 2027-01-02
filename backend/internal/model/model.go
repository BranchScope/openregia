// Package model holds every entity saved in the database.
package model

// All lists the tables in the order they must be created.
func All() []any {
	return []any{
		&User{}, &Role{}, &RolePermission{}, &Session{}, &ApiKey{}, &Passkey{}, &LoginToken{}, &SettingRow{}, &AuditLog{},
		&StorageLocation{}, &Station{}, &Mount{}, &HlsStream{}, &Relay{},
		&Media{}, &TrackLyrics{}, &MediaSound{}, &MediaPair{}, &MediaSinging{}, &MediaXray{}, &MediaDetail{}, &MediaEnergy{}, &MediaPoint{}, &RotationDate{}, &Passage{}, &UnprocessableMedia{}, &CustomField{}, &Playlist{}, &PlaylistMedia{}, &PlaylistFolder{},
		&Clock{}, &Season{}, &Rundown{}, &Goal{}, &Language{}, &Match{}, &MatchStep{}, &Gift{}, &GiftDoor{}, &OpenNumbers{}, &ShopPlace{}, &ShopSay{}, &StatusStop{}, &StatusWork{}, &AdSales{}, &Quote{}, &BulletinPlan{}, &BulletinIssue{}, &BulletinReader{}, &SupportPlan{}, &Supporter{}, &InsteadPlay{}, &Computer{}, &Eye{}, &Streamer{}, &Feed{}, &PhoneLine{}, &ScheduleItem{}, &LiveSession{}, &PlanRun{}, &ShiftLog{}, &GuestConsent{}, &QueueItem{}, &SongHistory{}, &PastCredit{}, &SongRequest{}, &SongVote{}, &Campaign{}, &Announcement{}, &StudioMessage{}, &Practice{}, &PreparedShow{}, &Pad{}, &Jingle{}, &Audition{}, &AuditionVote{}, &Submission{}, &Shift{}, &DJChat{}, &Automation{}, &Alarm{},
		&Listener{}, &Analytics{}, &Webhook{}, &LiveVideo{}, &ViewerSample{}, &ChartWeek{}, &GivenShow{}, &TakenShow{}, &Quiz{}, &QuizAnswer{}, &VenueNight{}, &MonthPost{}, &MonthSponsor{}, &MonthPage{}, &YearPage{}, &Template{}, &MonthSent{}, &SponsorDoor{}, &SponsorAsk{}, &BotAccount{}, &BotCall{}, &SftpUser{}, &Podcast{}, &Episode{}, &BoardItem{}, &Show{}, &Clip{}, &PushSub{}, &HeartList{}, &Heart{}, &RoomPerson{}, &RoomMessage{}, &Event{}, &EventGoing{}, &TelegramChat{}, &Device{}, &DeviceChoice{}, &Vital{}, &MusicSource{}, &Fetch{}, &AirPart{}, &EpisodePlay{}, &Experiment{}, &PersonCode{}, &ListenerDay{}, &SmartHome{}, &DeckKey{}, &Reel{}, &Bed{}, &NewsItem{}, &Newscast{}, &NewsDesk{}, &Serial{}, &PastMark{}, &PastMorning{}, &MemoryEntry{}, &MemoryPerson{}, &MemoryVisit{}, &Tape{}, &ArchivePiece{}, &ArchiveItem{}, &ArchiveAsk{}, &TwoRule{}, &TwoAsk{}, &Poster{}, &SocialAccount{}, &Post{}, &PostPart{},
	}
}
