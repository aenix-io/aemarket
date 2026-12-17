package service

import (
	"fmt"
	"image"
	_ "image/gif" // image sizes of uploads
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/internal/store"
	pub "github.com/aenix-io/aemarket/pkg/content"
)

// The videos of the Content section and the resumable uploads that bring
// their files (and the posts' images) into the blob store.

// MaxContentUpload is the largest file an upload takes: a long video.
const MaxContentUpload = 16 << 30

// uploadTTL is how long an unfinished upload is kept.
const uploadTTL = 48 * time.Hour

// UploadState is where an upload is.
type UploadState struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Size   int64  `json:"size"`
	Offset int64  `json:"offset"`
}

func (s *Service) uploadDir() (string, error) {
	if s.Files == nil {
		return "", errf(http.StatusPreconditionFailed, "noFileStore", "Files cannot be stored on this server yet. An administrator needs to set up file storage.")
	}
	d := filepath.Join(s.Files.Dir(), "tmp", "uploads")
	return d, os.MkdirAll(d, 0o750)
}

// StartUpload opens a resumable upload.
func (s *Service) StartUpload(actor, name, ctype string, size int64) (UploadState, error) {
	name = strings.TrimSpace(filepath.Base(name))
	if name == "" || name == "." {
		return UploadState{}, invalid("An upload needs the file's name.")
	}
	if size <= 0 || size > MaxContentUpload {
		return UploadState{}, invalid("The file must be larger than zero and at most %d GB.", MaxContentUpload>>30)
	}
	if ctype == "" {
		ctype = mime.TypeByExtension(filepath.Ext(name))
	}
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	dir, err := s.uploadDir()
	if err != nil {
		return UploadState{}, err
	}
	id, err := randomToken(18)
	if err != nil {
		return UploadState{}, err
	}
	u := &upload{ID: id, Name: name, Type: ctype, Size: size, Path: filepath.Join(dir, id), Actor: actor, Started: s.Now()}
	f, err := os.OpenFile(u.Path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return UploadState{}, err
	}
	_ = f.Close()
	s.publishSt.mu.Lock()
	if s.publishSt.uploads == nil {
		s.publishSt.uploads = map[string]*upload{}
	}
	for k, x := range s.publishSt.uploads {
		if s.Now().Sub(x.Started) > uploadTTL {
			_ = os.Remove(x.Path)
			delete(s.publishSt.uploads, k)
		}
	}
	s.publishSt.uploads[id] = u
	s.publishSt.mu.Unlock()
	return UploadState{ID: id, Name: name, Type: ctype, Size: size}, nil
}

func (s *Service) findUpload(actor, id string) (*upload, error) {
	s.publishSt.mu.Lock()
	defer s.publishSt.mu.Unlock()
	u, ok := s.publishSt.uploads[id]
	if !ok || u.Actor != actor {
		return nil, errf(http.StatusNotFound, "uploadNotFound", "The upload \"%s\" is no longer in progress. Start it again.", id)
	}
	return u, nil
}

// UploadOffset is how much of an upload arrived.
func (s *Service) UploadOffset(actor, id string) (UploadState, error) {
	u, err := s.findUpload(actor, id)
	if err != nil {
		return UploadState{}, err
	}
	s.publishSt.mu.Lock()
	defer s.publishSt.mu.Unlock()
	return UploadState{ID: u.ID, Name: u.Name, Type: u.Type, Size: u.Size, Offset: u.Offset}, nil
}

// PutChunk writes a chunk at start; the chunk must begin where the upload
// stands (a resent chunk that is already stored is accepted and skipped).
func (s *Service) PutChunk(actor, id string, start, total int64, r io.Reader) (UploadState, error) {
	u, err := s.findUpload(actor, id)
	if err != nil {
		return UploadState{}, err
	}
	s.publishSt.mu.Lock()
	defer s.publishSt.mu.Unlock()
	if total != u.Size {
		return UploadState{}, invalid("The file is now %d bytes, but the upload was started for %d bytes. Start the upload again.", total, u.Size)
	}
	if start > u.Offset {
		return UploadState{}, errf(http.StatusConflict, "uploadGap", "The upload stopped at byte %d. Continue from there.", u.Offset)
	}
	f, err := os.OpenFile(u.Path, os.O_WRONLY, 0)
	if err != nil {
		return UploadState{}, err
	}
	defer func() { _ = f.Close() }()
	// Skip what is already stored of a resent chunk.
	if skip := u.Offset - start; skip > 0 {
		if _, err := io.CopyN(io.Discard, r, skip); err != nil {
			return UploadState{ID: u.ID, Offset: u.Offset, Size: u.Size}, nil
		}
	}
	if _, err := f.Seek(u.Offset, io.SeekStart); err != nil {
		return UploadState{}, err
	}
	n, err := io.Copy(f, io.LimitReader(r, u.Size-u.Offset))
	u.Offset += n
	if err != nil {
		// What arrived is kept; the client resumes from the offset.
		return UploadState{ID: u.ID, Name: u.Name, Type: u.Type, Size: u.Size, Offset: u.Offset}, nil
	}
	return UploadState{ID: u.ID, Name: u.Name, Type: u.Type, Size: u.Size, Offset: u.Offset}, nil
}

// FinishUpload moves a complete upload into the blob store and describes
// it (an image's size).
func (s *Service) FinishUpload(actor, id string) (pub.Media, error) {
	u, err := s.findUpload(actor, id)
	if err != nil {
		return pub.Media{}, err
	}
	s.publishSt.mu.Lock()
	if u.Offset != u.Size {
		s.publishSt.mu.Unlock()
		return pub.Media{}, errf(http.StatusConflict, "uploadIncomplete", "Only %d of %d bytes have arrived. Wait until the upload finishes.", u.Offset, u.Size)
	}
	delete(s.publishSt.uploads, id)
	s.publishSt.mu.Unlock()
	defer func() { _ = os.Remove(u.Path) }()
	f, err := os.Open(u.Path)
	if err != nil {
		return pub.Media{}, err
	}
	defer func() { _ = f.Close() }()
	sha, size, err := s.Files.Put(f, MaxContentUpload)
	if err != nil {
		return pub.Media{}, err
	}
	m := pub.Media{SHA: sha, Name: u.Name, Type: u.Type, Size: size}
	if m.IsImage() {
		if _, err := f.Seek(0, io.SeekStart); err == nil {
			if cfg, _, err := image.DecodeConfig(f); err == nil {
				m.Width, m.Height = cfg.Width, cfg.Height
			}
		}
	}
	return m, nil
}

// VideoInput is a video's editable fields.
type VideoInput struct {
	ArticleID   *string        `json:"article_id,omitempty"`
	File        *pub.Media     `json:"file,omitempty" jsonschema:"the video's file from an upload (sha, name, type, size)"`
	Title       *string        `json:"title,omitempty"`
	Description *string        `json:"description,omitempty"`
	Chapters    *[]pub.Chapter `json:"chapters,omitempty" jsonschema:"chapters: at as MM:SS or H:MM:SS and title; the first at 00:00, at least three, at least 10 seconds apart"`
	Tags        *[]string      `json:"tags,omitempty"`
	Category    *string        `json:"category,omitempty" jsonschema:"YouTube category id, e.g. 28 Science & Technology"`
	Lang        *string        `json:"lang,omitempty"`
	Privacy     *string        `json:"privacy,omitempty" jsonschema:"public, unlisted or private"`
	PublishAt   *string        `json:"publish_at,omitempty" jsonschema:"RFC 3339; only with privacy private"`
	ForKids     *bool          `json:"for_kids,omitempty"`
	Synthetic   *bool          `json:"synthetic,omitempty"`
	Thumbnail   *pub.Media     `json:"thumbnail,omitempty"`
	Captions    *[]pub.Caption `json:"captions,omitempty"`
	Playlist    *string        `json:"playlist,omitempty"`
	Shorts      *bool          `json:"shorts,omitempty"`
}

func (in VideoInput) apply(v *pub.Video) error {
	if in.ArticleID != nil {
		v.ArticleID = trimPtr(in.ArticleID)
	}
	if in.File != nil {
		if !in.File.IsVideo() {
			return invalid("The video's file must be a video, not %s.", in.File.Type)
		}
		v.File = *in.File
	}
	if in.Title != nil {
		v.Title = strings.TrimSpace(*in.Title)
	}
	if in.Description != nil {
		v.Description = strings.TrimRight(*in.Description, " \n")
	}
	if in.Chapters != nil {
		v.Chapters = append([]pub.Chapter(nil), (*in.Chapters)...)
	}
	if in.Tags != nil {
		var tags []string
		for _, t := range *in.Tags {
			if t = strings.TrimSpace(t); t != "" {
				tags = append(tags, t)
			}
		}
		v.Tags = tags
	}
	if in.Category != nil {
		v.Category = trimPtr(in.Category)
	}
	if in.Lang != nil {
		v.Lang = trimPtr(in.Lang)
	}
	if in.Privacy != nil {
		switch p := trimPtr(in.Privacy); p {
		case "", "public", "unlisted", "private":
			v.Privacy = p
		default:
			return invalid("A video is public, unlisted or private.")
		}
	}
	if in.PublishAt != nil {
		at := trimPtr(in.PublishAt)
		if at != "" {
			t, err := time.Parse(time.RFC3339, at)
			if err != nil {
				return invalid("The publishing time \"%s\" is not a date and time. Pick it again.", at)
			}
			at = t.UTC().Format(time.RFC3339)
		}
		v.PublishAt = at
	}
	if in.ForKids != nil {
		v.ForKids = *in.ForKids
	}
	if in.Synthetic != nil {
		v.Synthetic = *in.Synthetic
	}
	if in.Thumbnail != nil {
		if in.Thumbnail.SHA == "" {
			v.Thumbnail = nil
		} else {
			t := *in.Thumbnail
			v.Thumbnail = &t
		}
	}
	if in.Captions != nil {
		v.Captions = append([]pub.Caption(nil), (*in.Captions)...)
	}
	if in.Playlist != nil {
		v.Playlist = trimPtr(in.Playlist)
	}
	if in.Shorts != nil {
		v.Shorts = *in.Shorts
	}
	return nil
}

// Videos lists the videos, newest first.
func (s *Service) Videos() []pub.Video {
	vs := s.store.Publishing().Videos
	out := make([]pub.Video, 0, len(vs))
	for i := len(vs) - 1; i >= 0; i-- {
		out = append(out, vs[i])
	}
	return out
}

// Video is one video.
func (s *Service) Video(id string) (pub.Video, error) {
	v, ok := findVideo(s.store.Publishing().Videos, id)
	if !ok {
		return pub.Video{}, contentNotFound("video", id)
	}
	return v, nil
}

// CreateVideo files a video.
func (s *Service) CreateVideo(actor string, in VideoInput) (pub.Video, error) {
	now := s.Now()
	v := pub.Video{ID: newID(now), Category: "28", Privacy: "private", CreatedBy: actor, CreatedAt: now.UTC().Format(time.RFC3339)}
	if err := in.apply(&v); err != nil {
		return pub.Video{}, err
	}
	if v.Title == "" {
		v.Title = strings.TrimSuffix(v.File.Name, filepath.Ext(v.File.Name))
	}
	if err := s.store.Apply(actor, "content: add the video "+v.Title, store.Change{Publish: store.PublishChange{Videos: []pub.Video{v}}}); err != nil {
		return pub.Video{}, err
	}
	return v, nil
}

// UpdateVideo edits a video; its YouTube variant's approval is dropped
// when the metadata changed, since the variant publishes it.
func (s *Service) UpdateVideo(actor, id string, in VideoInput) (pub.Video, error) {
	p := s.store.Publishing()
	v, ok := findVideo(p.Videos, id)
	if !ok {
		return pub.Video{}, contentNotFound("video", id)
	}
	if v.Result.VideoID != "" {
		return pub.Video{}, errf(http.StatusConflict, "videoUploaded", "This video is already on YouTube. Change it there.")
	}
	if err := in.apply(&v); err != nil {
		return pub.Video{}, err
	}
	v.UpdatedAt = s.stamp()
	ch := store.Change{Publish: store.PublishChange{Videos: []pub.Video{v}}}
	for _, x := range p.Variants {
		if x.VideoID == id && x.Destination == pub.DestYouTube && x.ApprovedHash != "" && x.Editable() {
			x.Title = v.Title
			x.Parts = []pub.Part{{Text: v.FullDescription()}}
			x.Fields = videoFields(v)
			x.Settle()
			ch.Publish.Variants = append(ch.Publish.Variants, x)
		}
	}
	if err := s.store.Apply(actor, "content: edit the video "+v.Title, ch); err != nil {
		return pub.Video{}, err
	}
	return v, nil
}

// videoFields are the video's metadata as the YouTube variant's fields,
// so the variant's hash (and its approval) covers them.
func videoFields(v pub.Video) map[string]string {
	f := map[string]string{
		"tags": strings.Join(v.Tags, ","), "category": v.Category, "privacy": v.Privacy,
		"publish_at": v.PublishAt, "lang": v.Lang, "playlist": v.Playlist,
		"for_kids": fmt.Sprint(v.ForKids), "synthetic": fmt.Sprint(v.Synthetic), "shorts": fmt.Sprint(v.Shorts), "file": v.File.SHA,
	}
	if v.Thumbnail != nil {
		f["thumbnail"] = v.Thumbnail.SHA
	}
	var caps []string
	for _, c := range v.Captions {
		caps = append(caps, c.Lang+":"+c.SHA)
	}
	f["captions"] = strings.Join(caps, ",")
	for k, x := range f {
		if x == "" {
			delete(f, k)
		}
	}
	return f
}

// DeleteVideo removes a video that is not on YouTube.
func (s *Service) DeleteVideo(actor, id string) error {
	v, err := s.Video(id)
	if err != nil {
		return err
	}
	if v.Result.VideoID != "" {
		return errf(http.StatusConflict, "videoUploaded", "This video is on YouTube, so it stays on record.")
	}
	return s.store.Apply(actor, "content: delete the video "+v.Title, store.Change{Publish: store.PublishChange{DeleteVideos: []string{id}}})
}

// PublishVideo makes (or updates) the video's YouTube variant, which then
// goes through approval like any post.
func (s *Service) PublishVideo(actor, id, accountID, scheduledAt string) (VariantView, error) {
	p := s.store.Publishing()
	v, ok := findVideo(p.Videos, id)
	if !ok {
		return VariantView{}, contentNotFound("video", id)
	}
	if v.File.SHA == "" {
		return VariantView{}, invalid("Upload the video's file first.")
	}
	fields := videoFields(v)
	title := v.Title
	parts := []pub.Part{{Text: v.FullDescription()}}
	in := VariantInput{Title: &title, Parts: &parts, Fields: &fields, AccountID: &accountID, ScheduledAt: &scheduledAt}
	for _, x := range p.Variants {
		if x.VideoID == id && x.Destination == pub.DestYouTube && x.Editable() {
			return s.UpdateVariant(actor, x.ID, in)
		}
	}
	d, vid := string(pub.DestYouTube), id
	in.Destination, in.VideoID = &d, &vid
	if v.ArticleID != "" {
		in.ArticleID = &v.ArticleID
	}
	return s.CreateVariant(actor, in)
}
