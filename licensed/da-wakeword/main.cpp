// Copyright 2026 Andrej Friesen. All rights reserved.
// Not covered by the PolyForm Noncommercial license: see licensed/LICENSE.md.

// da-wakeword: microWakeWord detection for Linux, on a pipe.
//
//   da-wakeword --model okay_nabu.json [--model …] [--cutoff-offset <float>]
//
// Reads 16 kHz mono S16LE PCM on stdin and prints one line per detection on
// stdout, `detected <wake_word_id>`, where the id is the manifest's file name
// without `.json`. Nothing else ever goes to stdout; logs go to stderr. It
// exits 0 at the end of stdin and non-zero on any error, so a manifest or
// model that does not load fails before the first sample is read.
//
// It does what ESPHome's micro_wake_word component does on an ESP32
// (esphome/components/micro_wake_word: streaming_model.cpp and
// micro_wake_word.cpp). ESPHome's C++ is GPLv3, so nothing here is copied from
// it; the behaviour is re-implemented from reading it. The parts that must
// match what the models were trained on are marked "ESPHome:" below: the audio
// frontend's settings, the int8 quantization of its output, the op list, and
// how the sliding window of probabilities turns into a detection. Re-read those
// files when bumping the models.
//
// Every per-model setting comes from the model's manifest (version 2):
// probability_cutoff, sliding_window_size, feature_step_size and
// tensor_arena_size. A manifest of any other version is refused.
//
// `--features` is for the parity check against pymicro-features
// (tests/wakeword.nix): it prints the frontend's raw output, one line of 40
// integers per feature slice, and runs no model.

#include <algorithm>
#include <cerrno>
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <fstream>
#include <memory>
#include <sstream>
#include <string>
#include <vector>

#include <nlohmann/json.hpp>

#include "tensorflow/lite/micro/micro_allocator.h"
#include "tensorflow/lite/micro/micro_interpreter.h"
#include "tensorflow/lite/micro/micro_mutable_op_resolver.h"
#include "tensorflow/lite/micro/micro_resource_variable.h"
#include "tensorflow/lite/micro/schema/schema_generated.h"

extern "C" {
#include "tensorflow/lite/experimental/microfrontend/lib/frontend.h"
#include "tensorflow/lite/experimental/microfrontend/lib/frontend_util.h"
}

namespace {

constexpr int kSampleRate = 16000;

// ESPHome: preprocessor_settings.h. Every microWakeWord model was trained on
// features made with these, so they are not per-model settings.
constexpr int kFeatureSize = 40;
constexpr int kFeatureDurationMs = 30;
constexpr float kLowerBandLimit = 125.0f;
constexpr float kUpperBandLimit = 7500.0f;
constexpr int kNoiseSmoothingBits = 10;
constexpr float kNoiseEvenSmoothing = 0.025f;
constexpr float kNoiseOddSmoothing = 0.06f;
constexpr float kNoiseMinSignalRemaining = 0.05f;
constexpr bool kPcanEnable = true;
constexpr float kPcanStrength = 0.95f;
constexpr float kPcanOffset = 80.0f;
constexpr int kPcanGainBits = 21;
constexpr bool kLogScaleEnable = true;
constexpr int kLogScaleShift = 6;

// ESPHome: streaming_model.h. After a detection, and after loading, a model
// must see this many feature slices with a probability under the cutoff
// before it may fire again. In time that is this many × the manifest's
// feature_step_size (1 s at the usual 10 ms), which is what keeps one
// utterance from firing twice.
constexpr int kMinSlicesBeforeDetection = 100;

// ESPHome: the streaming models keep their state in resource variables. Their
// bookkeeping lives in an arena of its own (the state buffers themselves come
// from the tensor arena). ESPHome's 1024 bytes are sized for an ESP32's 32-bit
// pointers; 20 slots need more than that on a 64-bit host.
constexpr size_t kVariableArenaSize = 2048;
constexpr int kMaxResourceVariables = 20;

// The only manifest version whose fields this reads.
constexpr int kManifestVersion = 2;

bool verbose = false;  // --verbose: every probability to stderr

[[noreturn]] void die(const std::string& msg) {
  std::fprintf(stderr, "da-wakeword: %s\n", msg.c_str());
  std::exit(1);
}

struct Manifest {
  std::string id;          // file name without .json: okay_nabu
  std::string wake_word;   // "Okay Nabu"
  std::string model_path;  // resolved next to the manifest
  float probability_cutoff;
  size_t sliding_window_size;
  int feature_step_size;  // ms
  size_t tensor_arena_size;
};

std::string read_file(const std::string& path) {
  std::ifstream f(path, std::ios::binary);
  if (!f) die("cannot read " + path + ": " + std::strerror(errno));
  std::ostringstream ss;
  ss << f.rdbuf();
  return ss.str();
}

Manifest load_manifest(const std::string& path) {
  nlohmann::json j;
  try {
    j = nlohmann::json::parse(read_file(path));
  } catch (const nlohmann::json::exception& e) {
    die(path + ": not valid JSON: " + e.what());
  }
  if (!j.is_object()) die(path + ": not a manifest (expected a JSON object)");

  if (!j.contains("version") || !j["version"].is_number_integer())
    die(path + ": manifest has no integer \"version\"");
  const int version = j["version"].get<int>();
  if (version != kManifestVersion)
    die(path + ": manifest version " + std::to_string(version) +
        " is not supported (only version " + std::to_string(kManifestVersion) +
        " is); use a microWakeWord v2 model");
  if (j.value("type", "") != "micro")
    die(path + ": manifest type is not \"micro\"");
  if (!j.contains("micro") || !j["micro"].is_object())
    die(path + ": manifest has no \"micro\" section");

  const auto& micro = j["micro"];
  auto need = [&](const char* key) -> const nlohmann::json& {
    if (!micro.contains(key) || !micro[key].is_number())
      die(path + ": manifest has no number micro." + key);
    return micro[key];
  };

  Manifest m;
  std::string base = path.substr(path.find_last_of('/') + 1);
  if (base.size() > 5 && base.compare(base.size() - 5, 5, ".json") == 0)
    base.resize(base.size() - 5);
  m.id = base;
  m.wake_word = j.value("wake_word", m.id);
  if (!j.contains("model") || !j["model"].is_string())
    die(path + ": manifest has no \"model\" file name");
  std::string model = j["model"].get<std::string>();
  if (!model.empty() && model[0] != '/') {
    const auto slash = path.find_last_of('/');
    model = (slash == std::string::npos ? "" : path.substr(0, slash + 1)) + model;
  }
  m.model_path = model;
  m.probability_cutoff = need("probability_cutoff").get<float>();
  m.sliding_window_size = need("sliding_window_size").get<size_t>();
  m.feature_step_size = need("feature_step_size").get<int>();
  m.tensor_arena_size = need("tensor_arena_size").get<size_t>();
  if (m.probability_cutoff <= 0 || m.probability_cutoff > 1)
    die(path + ": micro.probability_cutoff must be in (0, 1]");
  if (m.sliding_window_size < 1) die(path + ": micro.sliding_window_size must be at least 1");
  if (m.feature_step_size < 1 || m.feature_step_size > kFeatureDurationMs)
    die(path + ": micro.feature_step_size must be 1.." + std::to_string(kFeatureDurationMs) + " ms");
  if (m.tensor_arena_size < 1) die(path + ": micro.tensor_arena_size must be positive");
  return m;
}

// ESPHome: register_streaming_ops_. The ops microWakeWord's streaming models use.
using OpResolver = tflite::MicroMutableOpResolver<20>;

void register_ops(OpResolver& r) {
  bool ok = r.AddCallOnce() == kTfLiteOk && r.AddVarHandle() == kTfLiteOk &&
            r.AddReshape() == kTfLiteOk && r.AddReadVariable() == kTfLiteOk &&
            r.AddStridedSlice() == kTfLiteOk && r.AddConcatenation() == kTfLiteOk &&
            r.AddAssignVariable() == kTfLiteOk && r.AddConv2D() == kTfLiteOk &&
            r.AddMul() == kTfLiteOk && r.AddAdd() == kTfLiteOk && r.AddMean() == kTfLiteOk &&
            r.AddFullyConnected() == kTfLiteOk && r.AddLogistic() == kTfLiteOk &&
            r.AddQuantize() == kTfLiteOk && r.AddDepthwiseConv2D() == kTfLiteOk &&
            r.AddAveragePool2D() == kTfLiteOk && r.AddMaxPool2D() == kTfLiteOk &&
            r.AddPad() == kTfLiteOk && r.AddPack() == kTfLiteOk && r.AddSplitV() == kTfLiteOk;
  if (!ok) die("registering the model ops failed");
}

class Model {
 public:
  Model(const Manifest& m, float cutoff_offset) : m_(m) {
    model_data_ = read_file(m.model_path);
    model_ = tflite::GetModel(model_data_.data());
    if (model_->version() != TFLITE_SCHEMA_VERSION)
      die(m.model_path + ": TFLite schema version " + std::to_string(model_->version()) +
          " is not supported");
    register_ops(resolver_);

    // ESPHome: probability cutoffs are compared quantized to 0..255.
    const float cutoff = std::clamp(m.probability_cutoff + cutoff_offset, 0.01f, 0.99f);
    cutoff_ = static_cast<uint8_t>(cutoff * 255);
    probabilities_.assign(m.sliding_window_size, 0);

    allocate();
    reset();
    std::fprintf(stderr,
                 "da-wakeword: loaded %s (\"%s\"): cutoff %.3f, window %zu, step %d ms, arena %zu bytes\n",
                 m.id.c_str(), m.wake_word.c_str(), cutoff_ / 255.0, m.sliding_window_size,
                 m.feature_step_size, arena_.size());
  }

  const Manifest& manifest() const { return m_; }

  // Feeds one feature slice. Returns true when the wake word is detected.
  bool feed(const int8_t features[kFeatureSize]) {
    TfLiteTensor* input = interpreter_->input(0);
    const int stride = input->dims->data[1];
    std::memcpy(tflite::GetTensorData<int8_t>(input) + kFeatureSize * stride_step_, features,
                kFeatureSize);
    ++stride_step_;

    bool fresh = false;
    if (stride_step_ >= stride) {
      stride_step_ = 0;
      if (interpreter_->Invoke() != kTfLiteOk) die(m_.id + ": inference failed");
      last_ = (last_ + 1) % probabilities_.size();
      probabilities_[last_] = interpreter_->output(0)->data.uint8[0];
      fresh = true;
      if (verbose) std::fprintf(stderr, "%s %u\n", m_.id.c_str(), probabilities_[last_]);
    }
    // ESPHome: the cool-down only counts down while the latest probability is
    // under the cutoff.
    if (probabilities_[last_] < cutoff_) ignore_ = std::min(ignore_ + 1, 0);

    if (!fresh || ignore_ < 0) return false;
    uint32_t sum = 0;
    for (uint8_t p : probabilities_) sum += p;
    if (sum <= static_cast<uint32_t>(cutoff_) * probabilities_.size()) return false;
    reset();
    return true;
  }

 private:
  void reset() {
    std::fill(probabilities_.begin(), probabilities_.end(), 0);
    ignore_ = -kMinSlicesBeforeDetection;
  }

  void new_variables() {
    var_alloc_ = tflite::MicroAllocator::Create(var_arena_, kVariableArenaSize);
    vars_ = tflite::MicroResourceVariables::Create(var_alloc_, kMaxResourceVariables);
    if (var_alloc_ == nullptr || vars_ == nullptr)
      die(m_.id + ": the resource variables do not fit in their arena");
  }

  bool try_arena(size_t size) {
    arena_.assign(size, 0);
    new_variables();
    interpreter_ = std::make_unique<tflite::MicroInterpreter>(model_, resolver_, arena_.data(),
                                                              arena_.size(), vars_);
    if (interpreter_->AllocateTensors() == kTfLiteOk) return true;
    interpreter_.reset();
    return false;
  }

  // The manifest's arena size is what the model needs on an ESP32. A 64-bit
  // host has wider pointers in TFLM's bookkeeping, so, like ESPHome's
  // probe_arena_size_, try 1.5× and 2× that before giving up.
  void allocate() {
    const size_t base = m_.tensor_arena_size;
    for (size_t size : {base, base * 3 / 2, base * 2}) {
      size = (size + 15) & ~size_t{15};
      if (try_arena(size)) break;
    }
    if (!interpreter_)
      die(m_.id + ": the model does not fit in twice its manifest's tensor_arena_size (" +
          std::to_string(base) + " bytes)");

    TfLiteTensor* input = interpreter_->input(0);
    if (input->dims->size != 3 || input->dims->data[0] != 1 ||
        input->dims->data[2] != kFeatureSize || input->type != kTfLiteInt8)
      die(m_.id + ": the model's input is not int8 [1, stride, 40]");
    TfLiteTensor* output = interpreter_->output(0);
    if (output->dims->size != 2 || output->dims->data[0] != 1 || output->dims->data[1] != 1 ||
        output->type != kTfLiteUInt8)
      die(m_.id + ": the model's output is not uint8 [1, 1]");
  }

  Manifest m_;
  std::string model_data_;
  const tflite::Model* model_ = nullptr;
  OpResolver resolver_;
  alignas(16) uint8_t var_arena_[kVariableArenaSize];
  tflite::MicroAllocator* var_alloc_ = nullptr;
  tflite::MicroResourceVariables* vars_ = nullptr;
  std::vector<uint8_t> arena_;
  std::unique_ptr<tflite::MicroInterpreter> interpreter_;

  uint8_t cutoff_ = 0;
  std::vector<uint8_t> probabilities_;
  size_t last_ = 0;
  int stride_step_ = 0;
  int ignore_ = 0;
};

FrontendState make_frontend(int step_ms) {
  FrontendConfig c;
  c.window.size_ms = kFeatureDurationMs;
  c.window.step_size_ms = step_ms;
  c.filterbank.num_channels = kFeatureSize;
  c.filterbank.lower_band_limit = kLowerBandLimit;
  c.filterbank.upper_band_limit = kUpperBandLimit;
  c.noise_reduction.smoothing_bits = kNoiseSmoothingBits;
  c.noise_reduction.even_smoothing = kNoiseEvenSmoothing;
  c.noise_reduction.odd_smoothing = kNoiseOddSmoothing;
  c.noise_reduction.min_signal_remaining = kNoiseMinSignalRemaining;
  c.pcan_gain_control.enable_pcan = kPcanEnable;
  c.pcan_gain_control.strength = kPcanStrength;
  c.pcan_gain_control.offset = kPcanOffset;
  c.pcan_gain_control.gain_bits = kPcanGainBits;
  c.log_scale.enable_log = kLogScaleEnable;
  c.log_scale.scale_shift = kLogScaleShift;
  FrontendState s;
  if (!FrontendPopulateState(&c, &s, kSampleRate)) die("setting up the audio frontend failed");
  return s;
}

// ESPHome: generate_features_. The frontend's uint16 output, 0 to about 670,
// was divided by 25.6 in training and the model quantized 0..26 to int8:
// input = feature * 256 / (25.6 * 26) - 128, in integer maths.
void quantize(const FrontendOutput& out, int8_t features[kFeatureSize]) {
  constexpr int32_t scale = 256;
  constexpr int32_t div = 666;
  for (size_t i = 0; i < out.size; ++i) {
    int32_t v = (static_cast<int32_t>(out.values[i]) * scale + div / 2) / div + INT8_MIN;
    features[i] = static_cast<int8_t>(std::clamp<int32_t>(v, INT8_MIN, INT8_MAX));
  }
}

void usage() {
  std::fprintf(stderr,
               "usage: da-wakeword --model <manifest.json> [--model …] [--cutoff-offset <float>]\n"
               "       da-wakeword --features [--step-ms <ms>]\n"
               "--verbose prints every probability (0-255) to stderr.\n"
               "Reads 16 kHz mono S16LE PCM on stdin and prints \"detected <id>\" per detection.\n");
}

}  // namespace

int main(int argc, char** argv) {
  std::vector<std::string> manifests;
  float offset = 0;
  bool features_only = false;
  int features_step = 10;

  for (int i = 1; i < argc; ++i) {
    std::string a = argv[i];
    auto value = [&]() -> std::string {
      if (i + 1 >= argc) die(a + " needs a value");
      return argv[++i];
    };
    if (a == "--model") {
      manifests.push_back(value());
    } else if (a == "--cutoff-offset") {
      std::string v = value();
      char* end = nullptr;
      offset = std::strtof(v.c_str(), &end);
      if (end == v.c_str() || *end != '\0' || !std::isfinite(offset) || std::fabs(offset) > 0.5f)
        die("--cutoff-offset must be a number between -0.5 and 0.5, not " + v);
    } else if (a == "--verbose") {
      verbose = true;
    } else if (a == "--features") {
      features_only = true;
    } else if (a == "--step-ms") {
      features_step = std::atoi(value().c_str());
    } else if (a == "-h" || a == "--help") {
      usage();
      return 0;
    } else {
      usage();
      die("unknown argument " + a);
    }
  }
  if (!features_only && manifests.empty()) {
    usage();
    die("give at least one --model");
  }

  std::vector<std::unique_ptr<Model>> models;
  for (const auto& path : manifests) {
    Manifest m = load_manifest(path);
    // ESPHome refuses this too: the frontend runs once for every model.
    if (!models.empty() && m.feature_step_size != models[0]->manifest().feature_step_size)
      die(path + ": feature_step_size " + std::to_string(m.feature_step_size) +
          " differs from the other models'; they share one audio frontend");
    models.push_back(std::make_unique<Model>(m, offset));
  }
  const int step = models.empty() ? features_step : models[0]->manifest().feature_step_size;

  FrontendState frontend = make_frontend(step);
  std::setvbuf(stdout, nullptr, _IOLBF, 0);

  std::vector<int16_t> buf(1024);
  size_t have = 0;  // samples buffered, not yet consumed by the frontend
  int8_t features[kFeatureSize];
  for (;;) {
    const size_t n = std::fread(buf.data() + have, sizeof(int16_t), buf.size() - have, stdin);
    if (n == 0) break;
    have += n;
    size_t pos = 0;
    while (pos < have) {
      size_t read = 0;
      FrontendOutput out = FrontendProcessSamples(&frontend, buf.data() + pos, have - pos, &read);
      pos += read;
      if (out.size == 0) {
        if (read == 0) break;
        continue;
      }
      if (features_only) {
        for (size_t i = 0; i < out.size; ++i) std::printf(i ? " %u" : "%u", out.values[i]);
        std::printf("\n");
        continue;
      }
      quantize(out, features);
      for (auto& m : models)
        if (m->feed(features)) std::printf("detected %s\n", m->manifest().id.c_str());
    }
    std::memmove(buf.data(), buf.data() + pos, (have - pos) * sizeof(int16_t));
    have -= pos;
  }
  if (std::ferror(stdin)) die(std::string("reading stdin: ") + std::strerror(errno));
  FrontendFreeStateContents(&frontend);
  return 0;
}
