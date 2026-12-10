function run(args) {
    const spotify = args[0] === "spotify-state";
    const music = Application(spotify ? "com.spotify.client" : "com.apple.Music");
    const action = spotify ? null : args[0];
    if (!music.running()) {
        if (action) throw new Error("Music has quit");
        return null;
    }

    switch (action) {
        case "previous-track": music.previousTrack(); return;
        case "next-track": music.nextTrack(); return;
        case "toggle-play-pause": music.playpause(); return;
        case "seek": music.playerPosition = Number(args[1]); return;
    }

    const state = music.playerState();
    if (state !== "playing" && state !== "paused") return null;

    const track = music.currentTrack;
    return JSON.stringify({
        id: spotify ? undefined : track.persistentID(),
        title: track.name(),
        artist: track.artist(),
        album: track.album(),
        duration: spotify ? undefined : track.duration(),
        position: music.playerPosition(),
        sampled: new Date().toISOString(),
        playing: state === "playing"
    });
}
