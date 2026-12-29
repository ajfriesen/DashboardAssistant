// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

// One short-lived decoder per door call. The URL comes from stdin so it is
// absent from the process list. Only raw, letterboxed RGB goes to the overlay.
#include <libavformat/avformat.h>
#include <libavcodec/avcodec.h>
#include <libavutil/time.h>
#include <libswscale/swscale.h>
#include <stdio.h>
#include <string.h>
#include <unistd.h>

enum { WIDTH = 640, HEIGHT = 360, STRIDE = WIDTH * 3 };
static uint8_t rgb[HEIGHT * STRIDE];

int main(void) {
    char url[2049];
    if (!fgets(url, sizeof url, stdin) || strncmp(url, "rtsp://", 7))
        return 1;
    // Even a connected camera can stop producing decodable frames. Closing
    // stdout clears the stale picture and lets the overlay reconnect.
    alarm(8);
    av_log_set_level(AV_LOG_QUIET);
    AVFormatContext *input = NULL;
    AVDictionary *options = NULL;
    av_dict_set(&options, "rtsp_transport", "tcp", 0);
    av_dict_set(&options, "allowed_media_types", "video", 0);
    av_dict_set(&options, "timeout", "5000000", 0);
    av_dict_set(&options, "protocol_whitelist", "tcp,rtp,udp", 0);
    if (avformat_open_input(&input, url, av_find_input_format("rtsp"), &options) < 0)
        return 1;
    av_dict_free(&options);
    const AVCodec *decoder = NULL;
    int index = av_find_best_stream(input, AVMEDIA_TYPE_VIDEO, -1, -1, &decoder, 0);
    if (index < 0)
        return 1;
    AVCodecContext *ctx = avcodec_alloc_context3(decoder);
    if (!ctx || avcodec_parameters_to_context(ctx, input->streams[index]->codecpar) < 0)
        return 1;
    ctx->thread_count = 1;
    ctx->max_pixels = 2048 * 1152; // keep high-resolution streams out of the audio service
    if (avcodec_open2(ctx, decoder, NULL) < 0)
        return 1;

    AVPacket *packet = av_packet_alloc();
    AVFrame *frame = av_frame_alloc();
    struct SwsContext *scale = NULL;
    int64_t next = 0;
    while (packet && frame && av_read_frame(input, packet) >= 0) {
        int ok = packet->stream_index == index && avcodec_send_packet(ctx, packet) >= 0;
        av_packet_unref(packet);
        if (!ok)
            continue;
        while (avcodec_receive_frame(ctx, frame) >= 0) {
            int64_t now = av_gettime_relative();
            if (now < next)
                continue;
            alarm(5);
            next = now + 100000; // at most 10 fps on the software-rendered display
            int w, h;
            av_reduce(&w, &h, frame->width, frame->height, 4096);
            if (w <= 0 || h <= 0)
                return 1;
            if (WIDTH * h <= HEIGHT * w) {
                h = WIDTH * h / w;
                w = WIDTH;
            } else {
                w = HEIGHT * w / h;
                h = HEIGHT;
            }
            scale = sws_getCachedContext(scale, frame->width, frame->height,
                frame->format, w, h, AV_PIX_FMT_RGB24, SWS_BILINEAR, NULL, NULL, NULL);
            if (!scale)
                return 1;
            memset(rgb, 0, sizeof rgb);
            uint8_t *dest[4] = {rgb + (HEIGHT - h) / 2 * STRIDE + (WIDTH - w) / 2 * 3};
            int stride[4] = {STRIDE};
            if (sws_scale(scale, (const uint8_t *const *)frame->data, frame->linesize,
                          0, frame->height, dest, stride) != h ||
                fwrite(rgb, 1, sizeof rgb, stdout) != sizeof rgb || fflush(stdout))
                return 1;
        }
    }
    return 0;
}
