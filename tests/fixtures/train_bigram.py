"""Train a small token-transition fixture for the real llama.cpp adapter smoke test."""

import argparse
import math
from collections import Counter
import numpy as np
from gguf import GGUFWriter

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("output", help="path for the generated GGUF fixture")
args = parser.parse_args()

# Fit a one-token language model on a small original corpus by maximum likelihood.
corpus = ("once upon a time a little dot sat on a hill. "
          "the little dot saw a bright moon and a calm lake. "
          "a tiny dot can tell a small story. ")
chars = sorted(set(corpus + "onceuponatime"))
vocab = ["<unk>", "<s>", "</s>"] + ["▁" if c == " " else c for c in chars] + [f"<0x{i:02X}>" for i in range(256)]
indices = {c: i + 3 for i, c in enumerate(chars)}
counts = Counter(zip(corpus, corpus[1:]))
n, d, ff = len(vocab), 32, 64
embeddings = np.zeros((n, d), dtype=np.float32)
embeddings[:d] = np.eye(d, dtype=np.float32)
output = np.full((n, d), -3.0, dtype=np.float32)
for a in chars:
    for b in chars:
        output[indices[b], indices[a]] = math.log(0.01 + counts[a, b]) / math.sqrt(d)

writer = GGUFWriter(args.output, "llama")
writer.add_name("TinyDot locally trained bigram fixture")
writer.add_context_length(2048)
writer.add_embedding_length(d)
writer.add_block_count(1)
writer.add_feed_forward_length(ff)
writer.add_head_count(4)
writer.add_head_count_kv(4)
writer.add_rope_dimension_count(8)
writer.add_layer_norm_rms_eps(1e-5)
writer.add_tokenizer_model("llama")
writer.add_token_list(vocab)
writer.add_token_scores([0.0] * n)
writer.add_token_types([2, 3, 3] + [1] * len(chars) + [6] * 256)
writer.add_unk_token_id(0)
writer.add_bos_token_id(1)
writer.add_eos_token_id(2)
writer.add_add_bos_token(True)
writer.add_tensor("token_embd.weight", embeddings.copy())
writer.add_tensor("output_norm.weight", np.ones(d, dtype=np.float32))
writer.add_tensor("output.weight", output)
for name in ["attn_norm", "ffn_norm"]:
    writer.add_tensor(f"blk.0.{name}.weight", np.ones(d, dtype=np.float32))
for name in ["attn_q", "attn_k", "attn_v", "attn_output"]:
    writer.add_tensor(f"blk.0.{name}.weight", np.zeros((d, d), dtype=np.float32))
for name, shape in [("ffn_gate", (ff, d)), ("ffn_up", (ff, d)), ("ffn_down", (d, ff))]:
    writer.add_tensor(f"blk.0.{name}.weight", np.zeros(shape, dtype=np.float32))
writer.write_header_to_file()
writer.write_kv_data_to_file()
writer.write_tensors_to_file()
writer.close()
