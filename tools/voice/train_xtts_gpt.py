import os, random, time, glob, re, gc
import torch
DATA = args.get("data") or r"C:\Work\8523_TTS\data"
OUTP = args.get("out") or r"C:\Work\8523_TTS\train"
EPOCHS = int(args.get("epochs") or 6)
BATCH = int(args.get("batch") or 6)
ACC = int(args.get("accum") or 42)
MAX_STEPS = int(args.get("max_steps") or 0)
LR = float(args.get("lr") or 5e-6)
os.makedirs(OUTP, exist_ok=True)
BAD = re.compile(r"(시청해 주셔서|구독|좋아요|자막|MBC|KBS|SBS|감사합니다\.?$)")
rows = []
for line in open(os.path.join(DATA, "transcripts.tsv"), encoding="utf-8"):
    p = line.rstrip("\n").split("\t")
    if len(p) != 2:
        continue
    f, t = p
    t = t.strip()
    if len(t) < 2 or len(t) > 150 or BAD.search(t) or not re.search(r"[가-힣]", t):
        continue
    if not os.path.exists(os.path.join(DATA, "wavs", f)):
        continue
    rows.append((f, t))
random.seed(1)
random.shuffle(rows)
nval = max(50, len(rows) // 50)
val, tr = rows[:nval], rows[nval:]
for name, rr in (("metadata_train.csv", tr), ("metadata_eval.csv", val)):
    with open(os.path.join(DATA, name), "w", encoding="utf-8", newline="") as fo:
        fo.write("audio_file|text|speaker_name\n")
        for f, t in rr:
            fo.write("wavs/%s|%s|spk8523\n" % (f, t.replace("|", " ")))
print("train", len(tr), "eval", len(val))
from trainer import Trainer, TrainerArgs
from TTS.config.shared_configs import BaseDatasetConfig
from TTS.tts.datasets import load_tts_samples
from TTS.tts.layers.xtts.trainer.gpt_trainer import GPTArgs, GPTTrainer, GPTTrainerConfig
from TTS.tts.models.xtts import XttsAudioConfig
patch_xtts()
B = xtts_dir()
for n in [k for k, v in LOADED.items()]:
    unload(n)
gc.collect(); torch.cuda.empty_cache(); torch.cuda.reset_peak_memory_stats()
dcfg = BaseDatasetConfig(formatter="coqui", dataset_name="spk8523", path=DATA, meta_file_train="metadata_train.csv",
                         meta_file_val="metadata_eval.csv", language="ko")
margs = GPTArgs(max_conditioning_length=132300, min_conditioning_length=66150, debug_loading_failures=False,
                max_wav_length=255995, max_text_length=200,
                mel_norm_file=os.path.join(B, "mel_stats.pth"), dvae_checkpoint=os.path.join(B, "dvae.pth"),
                xtts_checkpoint=os.path.join(B, "model.pth"), tokenizer_file=os.path.join(B, "vocab.json"),
                gpt_num_audio_tokens=1026, gpt_start_audio_token=1024, gpt_stop_audio_token=1025,
                gpt_use_masking_gt_prompt_approach=True, gpt_use_perceiver_resampler=True)
acfg = XttsAudioConfig(sample_rate=22050, dvae_sample_rate=22050, output_sample_rate=24000)
cfg = GPTTrainerConfig(output_path=OUTP, model_args=margs, run_name="spk8523", project_name="MineMedia",
                       run_description="8523 voice", dashboard_logger="tensorboard", logger_uri=None, audio=acfg,
                       batch_size=BATCH, batch_group_size=48, eval_batch_size=BATCH, num_loader_workers=0,
                       eval_split_max_size=256, print_step=50, plot_step=100000, log_model_step=100000,
                       save_step=int(args.get("save_step") or 1000), save_n_checkpoints=3, save_checkpoints=True,
                       print_eval=False, optimizer="AdamW", optimizer_wd_only_on_weights=True,
                       optimizer_params={"betas": [0.9, 0.96], "eps": 1e-8, "weight_decay": 1e-2}, lr=LR,
                       lr_scheduler="MultiStepLR", lr_scheduler_params={"milestones": [50000 * 18, 150000 * 18, 300000 * 18], "gamma": 0.5, "last_epoch": -1},
                       test_sentences=[], epochs=EPOCHS, datasets=[dcfg])


class StopTrain(Exception):
    pass


class MMTrainer(GPTTrainer):
    def on_train_step_start(self, trainer):
        if hasattr(GPTTrainer, "on_train_step_start"):
            GPTTrainer.on_train_step_start(self, trainer)
        check_cancel(j)
        st = trainer.total_steps_done
        tot = MAX_STEPS or EPOCHS * max(1, len(trainer.train_loader))
        if st % 20 == 0:
            ls = trainer.keep_avg_train.avg_values if getattr(trainer, "keep_avg_train", None) else {}
            prog(j, min(0.99, st / max(1, tot)), "학습 %d/%d 걸음 · epoch %d · %s" % (st, tot, trainer.epochs_done + 1,
                 ", ".join("%s %.3f" % (k.replace("avg_", ""), v) for k, v in list(ls.items())[:3])))
        if MAX_STEPS and st >= MAX_STEPS:
            raise StopTrain("연습 끝")


model = MMTrainer.init_from_config(cfg)
train_s, eval_s = load_tts_samples(cfg, eval_split=True, eval_split_max_size=cfg.eval_split_max_size, eval_split_size=cfg.eval_split_size)
print("samples", len(train_s), len(eval_s))
trainer = Trainer(TrainerArgs(restore_path=args.get("restore") or None, skip_train_epoch=False, start_with_eval=False, grad_accum_steps=ACC),
                  cfg, output_path=OUTP, model=model, train_samples=train_s, eval_samples=eval_s)
t0 = time.time()
stopped = ""
try:
    trainer._fit()
except StopTrain as e:
    stopped = str(e)
    if args.get("save_on_stop"):
        trainer.save_checkpoint()
except Exception as e:
    stopped = repr(e)
    if "Cancelled" in type(e).__name__:
        trainer.save_checkpoint()
    else:
        raise
peak = torch.cuda.max_memory_allocated() / 1e9
ls = trainer.keep_avg_train.avg_values if getattr(trainer, "keep_avg_train", None) else {}
ck = sorted(glob.glob(os.path.join(OUTP, "**", "*.pth"), recursive=True), key=os.path.getmtime)
result = {"stopped": stopped, "seconds": round(time.time() - t0), "steps": trainer.total_steps_done, "batches_per_epoch": len(trainer.train_loader),
          "peak_gb": round(peak, 2), "loss": {k: round(v, 4) for k, v in ls.items()}, "checkpoints": ck[-4:], "run_dir": trainer.output_path}
del trainer, model
gc.collect(); torch.cuda.empty_cache()
