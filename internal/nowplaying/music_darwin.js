function run(args) {
    const spotify = args[0] === "com.spotify.client";
    const music = Application(spotify ? "com.spotify.client" : "com.apple.Music");
    const action = args[1];
    if (!music.running()) {
        if (action) throw new Error("Player has quit");
        return null;
    }

    switch (action) {
        case "previous-track": music.previousTrack(); return;
        case "next-track": music.nextTrack(); return;
        case "toggle-play-pause": music.playpause(); return;
        case "seek": music.playerPosition = Number(args[2]); return;
    }

    const state = music.playerState();
    if (state !== "playing" && state !== "paused") return null;

    const track = music.currentTrack;
    return JSON.stringify({
        id: spotify ? track.id() : track.persistentID(),
        title: track.name(),
        artist: track.artist(),
        album: track.album(),
        // Spotify reports duration in milliseconds and position in seconds.
        duration: spotify ? track.duration() / 1000 : track.duration(),
        position: music.playerPosition(),
        sampled: new Date().toISOString(),
        playing: state === "playing"
    });
}
